// SPDX-License-Identifier: MIT

package saving_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
)

func debt(id string, kind domain.AccountType, owed money.Money) domain.Account {
	a := account(id, kind, money.New(-owed.Amount, owed.Currency))
	a.Class, a.LiabilitySign = domain.ClassLiability, domain.LiabilityNegativeOwed
	return a
}

// payoff is a goal to pay off all of a debt by the end of June.
func payoff(id, name, debtID string, target money.Money) domain.Goal {
	return domain.Goal{ID: id, Name: name, AccountID: debtID, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		TargetAmount: target, CurrentAmount: money.Zero(target.Currency), CreatedAt: day(3, 1), TargetDate: day(6, 30)}
}

func TestGoalsForDebtsHaveWhatWasPaidOff(t *testing.T) {
	f := home(t, account("chk", domain.TypeChecking, usd(500000)),
		debt("car", domain.TypeLoan, usd(120000)), debt("villa", domain.TypeLoan, in("EUR", 40000)), debt("swiss", domain.TypeLoan, in("CHF", 40000)))
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "a", AccountID: "car", Date: day(3, 10), Amount: usd(20000)},
		domain.Transaction{ID: "b", AccountID: "villa", Date: day(3, 10), Amount: in("EUR", 8000)})
	kerneltest.Seed(t, f, kernel.Goals, payoff("car goal", "Freedom", "car", usd(120000)),
		payoff("villa goal", "A house of our own", "villa", usd(50000)), payoff("swiss goal", "No francs", "swiss", usd(50000)))
	f.Unreadable("the household owes francs without a rate")
	b := read(t, f)
	for id, want := range map[string]struct{ has, lacks, needs int64 }{
		"car goal": {20000, 100000, 10000}, // a quarter of $1,200, less the $200 of this month
		// €400 are $500. €80 are paid, which is $100, so $400 are left. A quarter of $500 is $125, and the
		// $100 of this month are part of it.
		"villa goal": {10000, 40000, 2500},
	} {
		g, ok := b.Goal(id)
		if !ok || g.Have != usd(want.has) || g.ToGo != usd(want.lacks) || g.Needs != usd(want.needs) {
			t.Errorf("%s has %v, lacks %v and needs %v", id, g.Have, g.ToGo, g.Needs)
		}
		if d, ok := b.Debt(g.Goal); !ok || b.SavedSomewhere(g.Goal) {
			t.Errorf("%s pays off %+v, and its money is in no account", id, d)
		}
		if _, asks := b.AsksFor(g.Goal); asks {
			t.Errorf("%s asks what is known", id)
		}
	}
	if g, _ := b.Goal("swiss goal"); g.Known() || g.Needs.IsPositive() {
		t.Errorf("without a rate: %+v", g)
	}
	car, _ := b.Account("car")
	if owed, err := b.Owed(car); err != nil || owed != usd(100000) {
		t.Errorf("%v is owed: %v", owed, err)
	}
}

func TestWhichGoalsAskForTheirDebt(t *testing.T) {
	bill := debt("power", domain.TypeUtilities, usd(9000))
	old := debt("old", domain.TypeLoan, usd(9000))
	old.Archived = true
	f := home(t, account("chk", domain.TypeChecking, usd(500000)), debt("car", domain.TypeLoan, usd(120000)), debt("boat", domain.TypeLoan, usd(0)), bill, old)
	named := func(id, name string) domain.Goal { return payoff(id, name, "", usd(120000)) }
	no := named("no", "Pay off the car")
	no.NotDebts = []string{"car"}
	reached := named("reached", "Pay off the car")
	reached.CurrentAmount = usd(120000)
	kerneltest.Seed(t, f, kernel.Goals, named("yes", "Pay off the car"), no, reached,
		named("boat", "Pay off the boat"), named("power", "Pay off the power"), named("old", "Pay off the old"), named("trip", "Trip"))
	b := read(t, f)
	for _, g := range b.All {
		d, asks := b.AsksFor(g)
		if asks != (g.ID == "yes") || asks && d.ID != "car" {
			t.Errorf("%s asks: %v, for %q", g.ID, asks, d.ID)
		}
	}
}

// What a goal has in no account may still be somebody's money, when the goal names where it saves.
func TestAGoalWithoutAPlace(t *testing.T) {
	b := read(t, home(t, account("chk", domain.TypeChecking, usd(500000)), debt("car", domain.TypeLoan, usd(120000))))
	for place, somewhere := range map[string]bool{"": false, "gone": false, "chk": true, "car": false} {
		if b.SavedSomewhere(domain.Goal{AccountID: place, CurrentAmount: usd(1)}) != somewhere {
			t.Errorf("a goal in %q: want %v", place, somewhere)
		}
	}
	if _, ok := b.Goal("gone"); ok {
		t.Error("a goal that is not there was found")
	}
}

func TestFreeForGoals(t *testing.T) {
	b := read(t, household(t))
	// Home says $3,818.00. The trip still asks for $100 of what it is worked out from.
	free, spendable, err := b.FreeForGoals(saving.View{})
	if err != nil || free.Amount != usd(391800) || spendable.Amount != usd(381800) || !free.Complete() {
		t.Errorf("%+v, %+v, %v", free, spendable, err)
	}
	poor, err := b.With([]domain.Goal{goal("all", usd(500000)), dated("trip", "ann", 10000)})
	if err != nil {
		t.Fatal(err)
	}
	if free, spendable, err := poor.FreeForGoals(saving.View{}); err != nil || !free.Amount.IsZero() || !spendable.Amount.IsZero() {
		t.Errorf("everything is set aside: %+v, %+v, %v", free, spendable, err)
	}
}

// $1,000 now, $600 rent on March 22nd and pay on the 28th, in ten days: $400 are left for ten days.
func TestDaily(t *testing.T) {
	household := func(t *testing.T, rent int64, goals ...domain.Goal) saving.Book {
		f := home(t, account("chk", domain.TypeChecking, usd(100000)))
		kerneltest.Seed(t, f, kernel.Recurring, bill("rent", usd(-rent), day(3, 22)), bill("pay", usd(200000), day(3, 28)))
		kerneltest.Seed(t, f, kernel.Goals, goals...)
		return read(t, f)
	}
	for name, c := range map[string]struct {
		rent, keep, aside int64
		want              saving.Daily
	}{
		"nothing is wanted":       {60000, 0, 0, saving.Daily{State: saving.DailyFree, Amount: usd(4000), Day: day(3, 27), Goals: usd(0)}},
		"some is for a goal":      {60000, 0, 30000, saving.Daily{State: saving.DailyFree, Amount: usd(1000), Day: day(3, 27), Goals: usd(30000)}},
		"all of it is for a goal": {60000, 0, 40000, saving.Daily{State: saving.DailyGoals, Amount: usd(0), Day: day(3, 22), Goals: usd(40000)}},
		"some is to stay":         {60000, 10000, 0, saving.Daily{State: saving.DailyFree, Amount: usd(3000), Day: day(3, 27), Goals: usd(0)}},
		"all of it is to stay":    {60000, 40000, 0, saving.Daily{State: saving.DailyNone, Amount: usd(0), Day: day(3, 22), Goals: usd(0)}},
		"less than is to stay":    {60000, 45000, 0, saving.Daily{State: saving.DailyShort, Amount: usd(0), Day: day(3, 22), Short: &money.Money{Amount: 5000, Currency: "USD"}, Goals: usd(0)}},
		"the rent is too much":    {110000, 5000, 0, saving.Daily{State: saving.DailyShort, Amount: usd(0), Day: day(3, 22), Short: &money.Money{Amount: 15000, Currency: "USD"}, Goals: usd(0)}},
	} {
		b := household(t, c.rent, goal("car", usd(c.aside)))
		b.Keep = usd(c.keep)
		f, err := b.Forecast(day(3, 31))
		if err != nil {
			t.Fatal(err)
		}
		got, err := b.Daily(f)
		if err != nil || got == nil {
			t.Fatalf("%s: %v, %v", name, got, err)
		}
		short := got.Short == nil && c.want.Short == nil || got.Short != nil && c.want.Short != nil && *got.Short == *c.want.Short
		if got.State != c.want.State || got.Amount != c.want.Amount || !got.Day.Equal(c.want.Day) || got.Goals != c.want.Goals || !short || got.Tight {
			t.Errorf("%s: %+v (%v)", name, got, got.Short)
		}
	}
	b := household(t, 60000)
	if f, err := b.Forecast(day(3, 27)); err != nil {
		t.Fatal(err)
	} else if got, err := b.Daily(f); err != nil || got != nil {
		t.Errorf("without an income in reach: %+v, %v", got, err)
	}
}

// $1,500 a month are $49.31 a day, and only $40 a day are there.
func TestDailyIsTightWhenTheUsualIsTooMuch(t *testing.T) {
	for spent, tight := range map[int64]bool{150000: true, 100000: false} {
		f := home(t, account("chk", domain.TypeChecking, usd(100000-3*(300000-spent))))
		usual(t, f, 300000, spent)
		kerneltest.Seed(t, f, kernel.Recurring, bill("rent", usd(-60000), day(3, 22)), bill("pay", usd(200000), day(3, 28)))
		b := read(t, f)
		ahead, err := b.Forecast(day(3, 31))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := b.Daily(ahead); err != nil || got == nil || got.Amount != usd(4000) || got.Tight != tight {
			t.Errorf("with %d spent a month: %+v, %v", spent, got, err)
		}
	}
}

// A payment to a loan is a transfer and no spending. What its bill asks for is not left for goals (#780).
func TestWhatBillsPayToDebtsIsNotLeft(t *testing.T) {
	between := func(from, to string, amount, arrives money.Money) []domain.Transaction {
		var out []domain.Transaction
		for i, first := range []time.Time{day(-0, 1), day(1, 1), day(2, 1)} {
			id := from + to + string(rune('a'+i))
			out = append(out, domain.Transaction{ID: "out-" + id, AccountID: from, TransferAccountID: to, Date: first.AddDate(0, 0, 9), Amount: amount.Neg()},
				domain.Transaction{ID: "to-" + id, AccountID: to, TransferAccountID: from, Date: first.AddDate(0, 0, 9), Amount: arrives})
		}
		return out
	}
	moved := func(to string, amount int64) []domain.Transaction {
		return between("chk", to, usd(amount), usd(amount))
	}
	bought := func(amount int64) (out []domain.Transaction) {
		for i, first := range []time.Time{day(0, 1), day(1, 1), day(2, 1)} {
			out = append(out, domain.Transaction{ID: "bought-" + string(rune('a'+i)), AccountID: "card", Date: first.AddDate(0, 0, 3), Amount: usd(-amount)})
		}
		return out
	}
	interest := domain.Transaction{ID: "interest", AccountID: "car", Date: day(2, 10), Amount: usd(-3000)}
	pays := payoff("car goal", "Freedom", "car", usd(900000))
	card := payoff("card goal", "No card", "card", usd(300000))
	for name, c := range map[string]struct {
		rows  []domain.Transaction
		goals []domain.Goal
		left  int64
	}{
		"nothing was paid yet":           {nil, []domain.Goal{pays}, 100000},
		"the bill":                       {moved("car", 20000), []domain.Goal{pays}, 80000},
		"a loan without a goal":          {moved("car", 20000), nil, 80000},
		"more than the bill is a choice": {moved("car", 50000), []domain.Goal{pays}, 80000},
		"less than the bill":             {moved("car", 5000), []domain.Goal{pays}, 95000},
		"$10 a month of it are interest": {append(moved("car", 20000), interest), []domain.Goal{pays}, 80000},
		"a card, for what it bought":     {append(moved("card", 30000), bought(30000)...), nil, 70000}, // spending
		"and $20 a month more":           {append(moved("card", 32000), bought(30000)...), nil, 68000},
		"a card that bought nothing":     {moved("card", 30000), nil, 97500},
		"a card that a goal pays off":    {moved("card", 30000), []domain.Goal{card}, 97500},
	} {
		car, visa := debt("car", domain.TypeLoan, usd(1000000)), debt("card", domain.TypeCreditCard, usd(500000))
		car.DueDayOfMonth, car.MinPayment, visa.DueDayOfMonth, visa.MinPayment = 25, usd(20000), 25, usd(2500)
		f := home(t, account("chk", domain.TypeChecking, usd(5000000)), car, visa)
		usual(t, f, 300000, 200000)
		kerneltest.Seed(t, f, kernel.Transactions, c.rows...)
		kerneltest.Seed(t, f, kernel.Goals, c.goals...)
		if b := read(t, f); b.Left == nil || *b.Left != usd(c.left) {
			t.Errorf("%s: %v is left, want %d", name, b.Left, c.left)
		}
	}
	// €100 of a month's €160 are a bill, which is $125. Nobody knows what a bill in francs comes to.
	villa, swiss := debt("villa", domain.TypeLoan, in("EUR", 1000000)), debt("swiss", domain.TypeLoan, in("CHF", 1000000))
	villa.DueDayOfMonth, villa.MinPayment, swiss.DueDayOfMonth, swiss.MinPayment = 25, in("EUR", 10000), 25, in("CHF", 10000)
	f := home(t, account("chk", domain.TypeChecking, usd(5000000)), account("francs", domain.TypeChecking, in("CHF", 5000000)), villa, swiss)
	usual(t, f, 300000, 200000)
	kerneltest.Seed(t, f, kernel.Transactions, slices.Concat(between("chk", "villa", usd(20000), in("EUR", 16000)),
		between("chk", "swiss", usd(20000), in("CHF", 16000)), between("francs", "villa", in("CHF", 1000), in("EUR", 1000)))...)
	if b := read(t, f); b.Left == nil || *b.Left != usd(87500) {
		t.Errorf("other currencies: %v is left", b.Left)
	}
}

// Voluntary loan payments beyond monthly bills that active payoff goals also ask for are reported once (#852).
func TestDebtGoalOverlap(t *testing.T) {
	moved := func(to string, amount int64) []domain.Transaction {
		var out []domain.Transaction
		for i, first := range []time.Time{day(0, 1), day(1, 1), day(2, 1)} {
			id := to + string(rune('a'+i))
			out = append(out,
				domain.Transaction{ID: "out-" + id, AccountID: "chk", TransferAccountID: to, Date: first.AddDate(0, 0, 4), Amount: usd(-amount)},
				domain.Transaction{ID: "to-" + id, AccountID: to, TransferAccountID: "chk", Date: first.AddDate(0, 0, 4), Amount: usd(amount)})
		}
		return out
	}
	goalFor := func(id string, targetDate time.Time) domain.Goal {
		g := payoff("goal-"+id, "Pay off "+id, id, usd(900000))
		g.CreatedAt = time.Date(2025, 11, 1, 0, 0, 0, 0, time.UTC)
		g.TargetDate = targetDate
		return g
	}
	// Without a usual month there is no overlap.
	if got, err := read(t, home(t, account("chk", domain.TypeChecking, usd(100000)))).DebtGoalOverlap(); err != nil || !got.IsZero() {
		t.Fatalf("no usual month: %v, %v", got, err)
	}
	for name, c := range map[string]struct {
		bill, paid, interest int64
		targetDate           time.Time
		withGoal             bool
		want                 int64
	}{
		"no goal":                 {paid: 50000, want: 0},
		"nothing paid":            {paid: 0, withGoal: true, targetDate: time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC), want: 0},
		"goal without bill":       {paid: 50000, withGoal: true, targetDate: time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC), want: 50000},
		"goal with bill":          {bill: 20000, paid: 50000, withGoal: true, targetDate: time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC), want: 30000},
		"paid only the bill":      {bill: 20000, paid: 20000, withGoal: true, targetDate: time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC), want: 0},
		"paid more than goal":     {bill: 20000, paid: 50000, withGoal: true, targetDate: time.Date(2028, 4, 1, 0, 0, 0, 0, time.UTC), want: 10000},
		"no bill with interest":   {paid: 50000, interest: 5000, withGoal: true, targetDate: time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC), want: 50000},
		"bill below the interest": {bill: 3000, paid: 50000, interest: 5000, withGoal: true, targetDate: time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC), want: 47000},
		"with bill and interest":  {bill: 20000, paid: 50000, interest: 5000, withGoal: true, targetDate: time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC), want: 30000},
	} {
		t.Run(name, func(t *testing.T) {
			car := debt("car", domain.TypeLoan, usd(900000))
			if c.bill > 0 {
				car.DueDayOfMonth, car.MinPayment = 25, usd(c.bill)
			}
			f := home(t, account("chk", domain.TypeChecking, usd(500000)), car)
			usual(t, f, 300000, 200000)
			if c.paid > 0 {
				kerneltest.Seed(t, f, kernel.Transactions, moved("car", c.paid)...)
			}
			if c.interest > 0 {
				for i, first := range []time.Time{day(0, 1), day(1, 1), day(2, 1)} {
					kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
						ID: "int-" + string(rune('a'+i)), AccountID: "car", Date: first.AddDate(0, 0, 5), Amount: usd(-c.interest),
					})
				}
			}
			if c.withGoal {
				kerneltest.Seed(t, f, kernel.Goals, goalFor("car", c.targetDate))
			}
			got, err := read(t, f).DebtGoalOverlap()
			if err != nil || got != usd(c.want) {
				t.Errorf("got %v (%v), want %d", got, err, c.want)
			}
		})
	}
}
