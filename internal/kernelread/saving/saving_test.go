// SPDX-License-Identifier: MIT

package saving_test

import (
	"errors"
	"math"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
)

func day(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }

func usd(minor int64) money.Money { return money.New(minor, "USD") }

func in(code string, minor int64) money.Money { return money.New(minor, code) }

func account(id string, kind domain.AccountType, opening money.Money) domain.Account {
	class := domain.ClassAsset
	if kind == domain.TypeCreditCard {
		class = domain.ClassLiability
	}
	return domain.Account{ID: id, Name: "The " + id, Currency: opening.Currency, Class: class, Type: kind,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: opening}
}

func bill(id string, amount money.Money, due time.Time) domain.Recurring {
	return domain.Recurring{ID: id, Label: "The " + id, Amount: amount, Cadence: domain.CadenceMonthly, NextDue: due, AccountID: "chk"}
}

// goal wants $10,000, or as much of its currency, and has an amount in the checking account.
func goal(id string, aside money.Money) domain.Goal {
	g := domain.Goal{ID: id, Name: id, TargetAmount: usd(1000000), CurrentAmount: usd(0), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}
	if !aside.IsZero() {
		g.Allocations = []domain.GoalAllocation{{AccountID: "chk", Amount: aside}}
	}
	return g
}

// monthly is a goal that gets an amount a month, in its place in the household's order.
func monthly(id string, place int, part money.Money) domain.Goal {
	g := goal(id, money.Money{})
	g.TargetAmount, g.CurrentAmount = in(part.Currency, 100000000), in(part.Currency, 0)
	g.FundingOrder, g.MonthlyContribution = place, part
	return g
}

// home is a household with a rate for the euro and none for the franc. It is March 18.
func home(t *testing.T, accounts ...domain.Account) *kerneltest.Fixture {
	t.Helper()
	f := kerneltest.New(t)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.do", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		household, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		household.BaseCurrency, household.FXRates = "USD", currency.Quotes(map[string]float64{"EUR": 1.25})
		return kernel.PutSettings(tx, household)
	}}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Accounts, accounts...)
	return f
}

// usual gives the household three months in which an amount came in and another one went out.
func usual(t *testing.T, f *kerneltest.Fixture, income, spending int64) {
	t.Helper()
	var rows []domain.Transaction
	for i, month := range []time.Time{day(-0, 1), day(1, 1), day(2, 1)} {
		id := string(rune('a' + i))
		rows = append(rows, domain.Transaction{ID: "in-" + id, AccountID: "chk", Date: month, Amount: usd(income)},
			domain.Transaction{ID: "out-" + id, AccountID: "chk", Date: month.AddDate(0, 0, 5), Amount: usd(-spending)})
	}
	kerneltest.Seed(t, f, kernel.Transactions, rows...)
}

func tryRead(t *testing.T, f *kerneltest.Fixture) (saving.Book, error) {
	t.Helper()
	return kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (saving.Book, error) { return saving.Read(r, f.Kernel.Now()) })
}

func read(t *testing.T, f *kerneltest.Fixture) saving.Book {
	t.Helper()
	b, err := tryRead(t, f)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestFreeIsWhatNothingElseNeeds(t *testing.T) {
	finished := goal("done", usd(30000))
	finished.Archived = true
	for name, c := range map[string]struct {
		opening int64
		goals   []domain.Goal
		items   []domain.Recurring
		rows    []domain.Transaction
		want    int64
	}{
		"nothing needs it":                    {opening: 200000, want: 200000},
		"two goals in one account":            {opening: 200000, goals: []domain.Goal{goal("a", usd(30000)), goal("b", usd(45001))}, want: 124999},
		"a finished goal that still holds it": {opening: 200000, goals: []domain.Goal{finished}, want: 170000},
		"a goal in euros":                     {opening: 200000, goals: []domain.Goal{goal("a", in("EUR", 10000))}, want: 187500},
		"a goal without a rate":               {opening: 200000, goals: []domain.Goal{goal("a", in("CHF", 1))}, want: 0},
		"more set aside than there is":        {opening: 200000, goals: []domain.Goal{goal("a", usd(150000)), goal("b", usd(50001))}, want: 0},
		"overdrawn":                           {opening: -5000, want: 0},
		"overdrawn, with a goal":              {opening: -5000, goals: []domain.Goal{goal("a", usd(100))}, want: 0},
		"a bill on the last day of the month": {opening: 200000, items: []domain.Recurring{bill("rent", usd(-50000), day(3, 31))}, want: 150000},
		"a bill of the next month":            {opening: 200000, items: []domain.Recurring{bill("rent", usd(-50000), day(4, 1))}, want: 200000},
		"a late bill":                         {opening: 200000, items: []domain.Recurring{bill("rent", usd(-50000), day(3, 10))}, want: 150000},
		"income is not there yet":             {opening: 200000, items: []domain.Recurring{bill("pay", usd(300000), day(3, 25))}, want: 200000},
		"a bill in euros":                     {opening: 200000, items: []domain.Recurring{bill("rent", in("EUR", -10000), day(3, 25))}, want: 187500},
		"a bill without a rate":               {opening: 200000, items: []domain.Recurring{bill("rent", in("CHF", -1), day(3, 25))}, want: 0},
		"a payment entered for a later day":   {opening: 200000, rows: []domain.Transaction{{ID: "t", AccountID: "chk", Date: day(3, 28), Amount: usd(-20000)}}, want: 180000},
		"goals and bills together": {opening: 200000, goals: []domain.Goal{goal("a", usd(100000))},
			items: []domain.Recurring{bill("rent", usd(-60000), day(3, 25)), bill("phone", usd(-39999), day(3, 20))}, want: 1},
		"goals and bills want more": {opening: 200000, goals: []domain.Goal{goal("a", usd(100000))},
			items: []domain.Recurring{bill("rent", usd(-60000), day(3, 25)), bill("phone", usd(-40001), day(3, 20))}, want: 0},
	} {
		t.Run(name, func(t *testing.T) {
			f := home(t, account("chk", domain.TypeChecking, usd(c.opening)))
			// The rules on what may be saved are not the question here: what is there has to be read right.
			b := read(t, f)
			kerneltest.Seed(t, f, kernel.Recurring, c.items...)
			kerneltest.Seed(t, f, kernel.Transactions, c.rows...)
			b = read(t, f)
			b, err := b.With(c.goals)
			if err != nil {
				t.Fatal(err)
			}
			if a, ok := b.Holder("chk"); !ok || a.Free != usd(c.want) {
				t.Errorf("got %v, want %d", a.Free, c.want)
			}
		})
	}
}

func TestOnlyCashHoldsMoneyForGoals(t *testing.T) {
	closed := account("old", domain.TypeSavings, usd(100))
	closed.Archived = true
	f := home(t, account("sav", domain.TypeSavings, usd(50000)), account("chk", domain.TypeChecking, usd(100)), closed,
		account("card", domain.TypeCreditCard, usd(-30000)), account("fund", domain.TypeInvestment, usd(900000)))
	b := read(t, f)
	var got []string
	for _, a := range b.Holders() {
		got = append(got, a.ID)
	}
	if !reflect.DeepEqual(got, []string{"chk", "sav"}) {
		t.Errorf("got %v", got)
	}
	if _, ok := b.Holder("fund"); ok {
		t.Error("an investment holds money for goals")
	}
}

func shares(t *testing.T, b saving.Book) map[string]int64 {
	t.Helper()
	gets, known, err := b.Shares()
	if err != nil || !known {
		t.Fatalf("known %v, %v", known, err)
	}
	out := map[string]int64{}
	for id, amount := range gets {
		out[id] = amount.Amount
	}
	return out
}

func TestSharesGoByTheOrderAndAddUp(t *testing.T) {
	paused, finished, reached := monthly("paused", 1, usd(60000)), monthly("finished", 1, usd(60000)), monthly("reached", 1, usd(60000))
	paused.PausedUntil, finished.Archived, reached.CurrentAmount = day(5, 1), true, reached.TargetAmount
	begun := monthly("a", 1, usd(60000))
	begun.CurrentAmount = usd(10000)
	begun.Contributions = []domain.GoalContribution{{ID: "x", Amount: usd(10000), At: day(3, 3)}}
	for name, c := range map[string]struct {
		income, spending int64
		goals            []domain.Goal
		want             map[string]int64
	}{
		"enough":             {300000, 200000, []domain.Goal{monthly("a", 1, usd(60000)), monthly("b", 2, usd(39999))}, map[string]int64{"a": 60000, "b": 39999}},
		"the last is short":  {300000, 200000, []domain.Goal{monthly("c", 3, usd(60000)), monthly("b", 2, usd(60000)), monthly("a", 1, usd(60000))}, map[string]int64{"a": 60000, "b": 40000, "c": 0}},
		"in euros":           {300000, 200000, []domain.Goal{monthly("a", 1, in("EUR", 40000)), monthly("b", 2, in("EUR", 60000))}, map[string]int64{"a": 40000, "b": 40000}},
		"without a rate":     {300000, 200000, []domain.Goal{monthly("a", 1, in("CHF", 40000)), monthly("b", 2, usd(100000))}, map[string]int64{"b": 100000}},
		"who asks for none":  {300000, 200000, []domain.Goal{paused, finished, reached, monthly("b", 2, usd(100000))}, map[string]int64{"b": 100000}},
		"part of it is done": {300000, 200000, []domain.Goal{begun, monthly("b", 2, usd(60000))}, map[string]int64{"a": 60000, "b": 40000}},
		"nothing is left":    {200000, 200000, []domain.Goal{monthly("a", 1, usd(60000))}, map[string]int64{"a": 0}},
		"too much is spent":  {200000, 300000, []domain.Goal{monthly("a", 1, usd(60000))}, map[string]int64{"a": 0}},
	} {
		t.Run(name, func(t *testing.T) {
			f := home(t, account("chk", domain.TypeChecking, usd(5000000)))
			usual(t, f, c.income, c.spending)
			b := read(t, f)
			if b.Left == nil || *b.Left != usd(c.income-c.spending) {
				t.Fatalf("left %v", b.Left)
			}
			b, err := b.With(c.goals)
			if err != nil {
				t.Fatal(err)
			}
			if got := shares(t, b); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

// TestSharesNeverGiveMoreThanIsLeft tries random households: what the goals get is what they want,
// or all that is left, to the cent, and nobody gets more than their part.
func TestSharesNeverGiveMoreThanIsLeft(t *testing.T) {
	f := home(t, account("chk", domain.TypeChecking, usd(5000000)))
	usual(t, f, 300000, 200000)
	book := read(t, f)
	random := rand.New(rand.NewPCG(1, 2))
	for range 500 {
		var goals []domain.Goal
		wants := int64(0)
		for i := range 1 + random.IntN(6) {
			part := 1 + random.Int64N(50000)
			wants += part
			goals = append(goals, monthly(string(rune('a'+i)), i+1, usd(part)))
		}
		b, err := book.With(goals)
		if err != nil {
			t.Fatal(err)
		}
		all := int64(0)
		got := shares(t, b)
		for _, g := range goals {
			if part := got[g.ID]; part < 0 || part > g.MonthlyContribution.Amount {
				t.Fatalf("%s gets %d of %v", g.ID, part, g.MonthlyContribution)
			}
			all += got[g.ID]
		}
		if all != min(wants, 100000) {
			t.Fatalf("goals that want %d get %d of 100000", wants, all)
		}
	}
}

func TestWithoutAUsualMonthNothingIsShared(t *testing.T) {
	f := home(t, account("chk", domain.TypeChecking, usd(5000000)))
	b, err := read(t, f).With([]domain.Goal{monthly("a", 1, usd(60000))})
	if err != nil {
		t.Fatal(err)
	}
	gets, known, err := b.Shares()
	if err != nil || known || len(gets) != 0 || b.Left != nil || b.Sharing(b.Goals) != nil {
		t.Errorf("got %v, %v, %v", gets, known, err)
	}
}

// TestTheFirstMonthHasLessLeft counts what was set aside this month: it came out of the same month.
func TestTheFirstMonthHasLessLeft(t *testing.T) {
	aside := func(id string, amount money.Money) domain.Goal {
		g := monthly(id, 1, in(amount.Currency, 60000))
		g.CurrentAmount = in(amount.Currency, 50000)
		g.Contributions = []domain.GoalContribution{{ID: "x", Amount: amount, At: day(3, 3)}}
		return g
	}
	for name, c := range map[string]struct {
		spending int64
		goals    []domain.Goal
		first    int64
	}{
		"some":                {200000, []domain.Goal{aside("a", usd(10000)), aside("b", in("EUR", 20000))}, 65000},
		"more than was left":  {299000, []domain.Goal{aside("a", usd(10000))}, 0},
		"taken out adds none": {200000, []domain.Goal{aside("a", usd(-10000))}, 100000},
		"nothing was left":    {310000, []domain.Goal{aside("a", usd(10000))}, -10000},
	} {
		f := home(t, account("chk", domain.TypeChecking, usd(5000000)))
		usual(t, f, 300000, c.spending)
		b, err := read(t, f).With(c.goals)
		if err != nil {
			t.Fatal(err)
		}
		if left := b.Sharing(b.Goals); left.First != c.first || left.Amount != 300000-c.spending {
			t.Errorf("%s: got %d and %d", name, left.First, left.Amount)
		}
	}
}

func TestWithLeavesTheBookAsItWas(t *testing.T) {
	f := home(t, account("chk", domain.TypeChecking, usd(200000)))
	kerneltest.Seed(t, f, kernel.Goals, goal("a", usd(30000)))
	before := read(t, f)
	after, err := before.With([]domain.Goal{goal("a", usd(50000)), goal("b", usd(1))})
	if err != nil {
		t.Fatal(err)
	}
	was, _ := before.Holder("chk")
	is, _ := after.Holder("chk")
	if was.Free != usd(170000) || is.Free != usd(149999) || len(before.Goals) != 1 {
		t.Errorf("got %v and %v", was.Free, is.Free)
	}
	if g, ok := after.Goal("b"); !ok || g.Have != usd(1) {
		t.Errorf("got %+v", g)
	}
	if _, ok := before.Goal("b"); ok {
		t.Error("the book as it was has the new goal")
	}
}

// TestDecidedTransfersAreNotFree keeps money that was given away on Allocate from being given to a goal
// as well, until the transfer is made (#570).
func TestDecidedTransfersAreNotFree(t *testing.T) {
	card := account("visa", domain.TypeCreditCard, usd(-90000))
	card.MinPayment, card.DueDayOfMonth = usd(10000), 28
	decided := func(id, from, to string, cents int64) domain.Earmark {
		return domain.Earmark{ID: id, FromID: from, DestinationID: to, DestinationKind: domain.EarmarkKindAccount, Amount: usd(cents), Currency: "USD", CreatedAt: day(3, 17)}
	}
	pays := bill("visa-bill", usd(-10000), day(3, 28))
	entered := func(to string, cents int64, on time.Time) []domain.Transaction {
		return []domain.Transaction{{ID: "out", Desc: "Move", AccountID: "chk", TransferAccountID: to, Date: on, Amount: usd(-cents)},
			{ID: "in", Desc: "Move", AccountID: to, TransferAccountID: "chk", Date: on, Amount: usd(cents)}}
	}
	for name, c := range map[string]struct {
		all   []domain.Earmark
		items []domain.Recurring
		moves []domain.Transaction
		want  int64
	}{
		"to savings":                     {all: []domain.Earmark{decided("a", "chk", "sav", 30000)}, want: 170000},
		"two of them":                    {all: []domain.Earmark{decided("a", "chk", "sav", 30000), decided("b", "chk", "visa", 5000)}, want: 165000},
		"it also pays the bill":          {all: []domain.Earmark{decided("b", "chk", "visa", 15000)}, items: []domain.Recurring{pays}, want: 185000},
		"the bill is more":               {all: []domain.Earmark{decided("b", "chk", "visa", 4000)}, items: []domain.Recurring{pays}, want: 190000},
		"from another account":           {all: []domain.Earmark{decided("a", "sav", "chk", 30000)}, want: 200000},
		"nobody said where the money is": {all: []domain.Earmark{decided("a", "", "sav", 30000)}, want: 200000},
		"from an account that is gone":   {all: []domain.Earmark{decided("a", "old", "sav", 30000)}, want: 200000},
		"entered for later this month":   {all: []domain.Earmark{decided("a", "chk", "sav", 30000)}, moves: entered("sav", 30000, day(3, 25)), want: 170000},
		"entered for next month":         {all: []domain.Earmark{decided("a", "chk", "sav", 30000)}, moves: entered("sav", 30000, day(4, 5)), want: 170000},
		"one of two is entered":          {all: []domain.Earmark{decided("a", "chk", "visa", 15000), decided("b", "chk", "visa", 4000)}, moves: entered("visa", 15000, day(3, 25)), want: 181000},
		"a part of it is entered":        {all: []domain.Earmark{decided("b", "chk", "visa", 15000)}, moves: entered("visa", 5000, day(3, 25)), want: 180000}, // it stays open, as on that day
		"more than there is":             {all: []domain.Earmark{decided("a", "chk", "sav", 300000)}, want: 0},
	} {
		t.Run(name, func(t *testing.T) {
			f := home(t, account("chk", domain.TypeChecking, usd(200000)), account("sav", domain.TypeSavings, usd(0)), card)
			kerneltest.Seed(t, f, kernel.Earmarks, c.all...)
			kerneltest.Seed(t, f, kernel.Recurring, c.items...)
			kerneltest.Seed(t, f, kernel.Transactions, c.moves...)
			b := read(t, f)
			for i := range c.items {
				if list, err := b.Ahead(day(3, 31)); err != nil || list[len(list)-1].DebtID != "visa" {
					t.Fatalf("item %d pays %+v, %v", i, list, err)
				}
			}
			if a, ok := b.Holder("chk"); !ok || a.Free != usd(c.want) {
				t.Errorf("%v is free, want %d", a.Free, c.want)
			}
		})
	}
}

// TestAmountsThatDoNotFitAreAnError keeps a sum that is too large from turning into free money.
func TestAmountsThatDoNotFitAreAnError(t *testing.T) {
	f := home(t, account("chk", domain.TypeChecking, usd(200000)))
	b := read(t, f)
	if _, err := b.With([]domain.Goal{goal("a", usd(math.MaxInt64)), goal("b", usd(1))}); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("got %v", err)
	}
}
