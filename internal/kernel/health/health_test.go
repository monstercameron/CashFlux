// SPDX-License-Identifier: MIT

package health_test

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// on is a day of 2026; month 0 is December 2025. Today is March 18.
func on(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

func usd(major int64) money.Money { return money.New(major*100, "USD") }

func holds(id string, kind domain.AccountType, amount money.Money) domain.Account {
	return domain.Account{ID: id, Name: "The " + id, Class: domain.ClassAsset, Type: kind, Currency: amount.Currency, OpeningBalance: amount, BalanceAsOf: on(3, 17)}
}

func owes(id string, kind domain.AccountType, amount, payment, limit int64) domain.Account {
	account := holds(id, kind, usd(amount))
	account.Class, account.MinPayment, account.CreditLimit = domain.ClassLiability, usd(payment), usd(limit)
	return account
}

func paid(id string, day time.Time, amount money.Money, category string) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "checking", Date: day, Payee: id, Amount: amount, CategoryID: category}
}

// months books the same income and spending in the months from first to last.
func months(first, last time.Month, in, out int64) []domain.Transaction {
	var list []domain.Transaction
	for month := first; month <= last; month++ {
		list = append(list, paid(fmt.Sprint("in", int(month)), on(month, 1), usd(in), ""), paid(fmt.Sprint("out", int(month)), on(month, 1), usd(-out), "food"))
	}
	return list
}

type home struct {
	*kerneltest.Fixture
	health.API
}

// household has a base of US dollars and no other exchange rate.
func household(t *testing.T, accounts []domain.Account, transactions ...domain.Transaction) home {
	t.Helper()
	f := kerneltest.New(t)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD"})
	}}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Accounts, accounts...)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "out", Name: "Eating out", ParentID: "food", Kind: domain.KindExpense}, domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Transactions, transactions...)
	return home{f, health.New(f.Kernel)}
}

// page reads the page and checks what holds for every household.
func (h home) page(t *testing.T) health.Page {
	t.Helper()
	page, err := h.Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if page.Empty {
		return page
	}
	if len(page.Factors)+len(page.NotCounted) != 6 {
		t.Errorf("%d factors and %d others", len(page.Factors), len(page.NotCounted))
	}
	evidence := map[health.FactorKind]bool{
		health.KeptFactor: page.Kept != nil, health.ReserveFactor: page.Reserve != nil, health.PaymentsFactor: page.Payments != nil,
		health.BudgetsFactor: page.Budgets != nil, health.CardsFactor: page.Cards != nil, health.WorthFactor: page.Worth != nil,
	}
	sum, of := 0, 0
	for _, factor := range page.Factors {
		sum, of = sum+factor.Points, of+factor.Of
		if !evidence[factor.Kind] {
			t.Errorf("%s has no evidence", factor.Kind)
		}
		delete(evidence, factor.Kind)
	}
	for kind, there := range evidence {
		if there {
			t.Errorf("%s does not count and has evidence", kind)
		}
	}
	if page.Score == nil {
		if sum+of != 0 {
			t.Errorf("points without a score: %+v", page.Factors)
		}
		return page
	}
	if sum-page.Score.Deducted != page.Score.Points || of != 100 {
		t.Errorf("%d of %d points and %d less are not %d", sum, of, page.Score.Deducted, page.Score.Points)
	}
	if (page.Score.Gap == "") != (page.Score.Points == 100) {
		t.Errorf("gap %q at %d", page.Score.Gap, page.Score.Points)
	}
	for _, trial := range page.Trials {
		tried(t, page, trial)
	}
	return page
}

func (p kinds) has(kind health.FactorKind) (health.NotCounted, bool) {
	at := slices.IndexFunc(p, func(n health.NotCounted) bool { return n.Kind == kind })
	if at < 0 {
		return health.NotCounted{}, false
	}
	return p[at], true
}

type kinds []health.NotCounted

func amounts(list []health.Item) string {
	out := ""
	for _, item := range list {
		out += fmt.Sprintf("%s %d ", item.ID, item.Amount.Amount/100)
	}
	return out
}

// family keeps 1,000 of 5,000 a month, has cash for two of the months, and pays off a car and a card.
func family(t *testing.T) home {
	accounts := []domain.Account{
		holds("checking", domain.TypeChecking, usd(0)), holds("savings", domain.TypeSavings, usd(3000)),
		owes("car", domain.TypeLoan, 9000, 400, 0), owes("visa", domain.TypeCreditCard, 1000, 50, 2000),
		owes("amex", domain.TypeCreditCard, 1500, 0, 5000), owes("store", domain.TypeCreditCard, 10, 0, 0),
	}
	accounts[3].InterestRateAPR = domain.APR(24)
	h := household(t, accounts, months(0, 2, 5000, 4000)...)
	kerneltest.Seed(t, h.Fixture, kernel.Budgets,
		domain.Budget{ID: "food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(500)},
		domain.Budget{ID: "fun", Name: "Fun", CategoryID: "fun", Period: domain.PeriodMonthly, Limit: usd(100)})
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, paid("feast", on(3, 10), usd(-538), "food"))
	return h
}

func TestTheWholePage(t *testing.T) {
	page := family(t).page(t)
	if page.Score == nil || page.Score.Gap != health.ReserveFactor || page.Score.Deducted != 0 || !page.Ready.IsZero() {
		t.Fatalf("%+v", page.Score)
	}
	if len(page.Bands) != 5 || page.Bands[0] != (health.BandRange{Band: health.Excellent, From: 80, To: 100}) || page.Bands[4] != (health.BandRange{Band: health.Critical, To: 24}) {
		t.Errorf("bands %+v", page.Bands)
	}
	if len(page.Months) != 3 || !page.Months[0].From.Equal(on(0, 1)) || !page.Months[2].To.Equal(on(2, 28)) || page.Months[1].Kept != usd(1000) {
		t.Errorf("months %+v", page.Months)
	}
	if k := page.Kept; k.Case != health.Keeps || k.In != usd(5000) || k.Out != usd(4000) || k.Left != usd(1000) || k.Percent != 2000 || k.Short != nil || k.Higher != nil || k.Debts != nil {
		t.Errorf("kept %+v", k)
	}
	// 3,000 at the start and 3,000 kept, less what March cost.
	if r := page.Reserve; r.Cash != usd(5462) || r.Month != usd(4000) || r.Tenths != 13 || *r.Short != usd(12000-5462) || amounts(r.Accounts) != "savings 3000 checking 2462 " {
		t.Errorf("reserve %+v", r)
	}
	if p := page.Payments; p.Case != health.Pays || p.Month != usd(450) || p.Income != usd(5000) || p.Percent != 900 || p.Short != nil || len(p.Debts) != 4 || p.Debts[0].ID != "car" || p.Debts[2].Known {
		t.Errorf("payments %+v", p)
	}
	if b := page.Budgets; b.Kept != 1 || b.Count != 2 || b.Last || !b.Month.Equal(on(3, 1)) || amounts(b.Over) != "food 38 " {
		t.Errorf("budgets %+v", b)
	}
	c := page.Cards
	if c.Owed != usd(2500) || c.Limits != usd(7000) || c.Percent != 3600 || *c.Short != usd(400) || len(c.Cards) != 3 {
		t.Fatalf("cards %+v", c)
	}
	if c.Cards[0].ID != "visa" || c.Cards[1].ID != "amex" || c.Cards[2].Limit != nil || *c.Cards[1].Limit != usd(5000) {
		t.Errorf("cards %+v", c.Cards)
	}
	if n := page.NotCounted; len(n) != 1 || n[0].Kind != health.WorthFactor || n[0].Reason != health.NoStart || !n[0].Day.Equal(on(-2, 1)) {
		t.Errorf("not counted %+v", n)
	}
	levels := map[health.FactorKind][2]int{health.KeptFactor: {20, 20}, health.ReserveFactor: {21, 50}, health.PaymentsFactor: {9, 36}, health.BudgetsFactor: {50, 100}, health.CardsFactor: {36, 30}}
	for _, factor := range page.Factors {
		if got := [2]int{factor.Level, factor.GoodLevel}; got != levels[factor.Kind] {
			t.Errorf("%s stands at %v, want %v", factor.Kind, got, levels[factor.Kind])
		}
		want := health.Short
		if factor.Kind == health.KeptFactor || factor.Kind == health.PaymentsFactor {
			want = health.OnTarget
		}
		if factor.Rating != want || factor.Percent == 0 || factor.GoodFrom == 0 {
			t.Errorf("%+v", factor)
		}
	}
	if page.Missing != nil || !page.CanEdit || page.Empty {
		t.Errorf("missing %v, %t, %t", page.Missing, page.CanEdit, page.Empty)
	}
}

// A loan that is paid with transfers is not spending, but it has to be paid.
func TestPaymentsOfLoansAreNamed(t *testing.T) {
	list := months(0, 2, 4000, 2500)
	for month := time.Month(0); month <= 2; month++ {
		out := paid(fmt.Sprint("loan", int(month)), on(month, 3), usd(-1500), "")
		out.TransferAccountID = "home"
		in := out
		in.ID, in.AccountID, in.TransferAccountID = out.ID+"-in", "home", "checking" // What is owed falls by it.
		list = append(list, out, in)
	}
	page := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(12000)), owes("home", domain.TypeMortgage, 300000, 1500, 0)}, list...).page(t)
	if k := page.Kept; k.Debts == nil || *k.Debts != usd(1500) || k.Out != usd(2500) || k.Left != usd(1500) || page.Reserve.Month != usd(4000) {
		t.Errorf("%+v", page.Kept)
	}
}

func TestShocks(t *testing.T) {
	page := family(t).page(t)
	if page.Basis != (health.Basis{Income: usd(5000), Spending: usd(4000), Cash: usd(5462), Owed: usd(2510)}) || len(page.Shocks) != 3 {
		t.Fatalf("%+v", page)
	}
	none := usd(0)
	cut, bill, rates := page.Shocks[0], page.Shocks[1], page.Shocks[2]
	if want := []health.Outcome{
		{Percent: 10, Bill: none, Case: health.Spares, Amount: usd(500), Year: none},
		{Percent: 20, Bill: none, Case: health.Spares, Amount: none, Year: none},
		{Percent: 30, Bill: none, Case: health.Lasts, Amount: none, Tenths: 109, Year: none},
		{Percent: 50, Bill: none, Case: health.Lasts, Amount: none, Tenths: 36, Year: none},
	}; cut.Kind != health.PayCut || cut.Standard != 1 || !reflect.DeepEqual(cut.Sizes, want) {
		t.Errorf("pay cut %+v", cut)
	}
	// 7,000 leaves 1,538 at 24% a year, the rate of the only card that has one.
	if last := bill.Sizes[3]; len(bill.Sizes) != 4 || bill.Sizes[1].Bill != usd(2000) || bill.Sizes[1].Case != health.Leaves || bill.Sizes[1].Amount != usd(3462) ||
		last.Bill != usd(7000) || last.Case != health.Owes || last.Amount != usd(1538) || last.Interest.Amount != 3076 {
		t.Errorf("bill %+v", bill)
	}
	if size := rates.Sizes[1]; len(rates.Sizes) != 3 || size.Percent != 5 || size.Case != health.CostsMore || size.Amount.Amount != 1046 || size.Year.Amount != 12550 {
		t.Errorf("rates %+v", rates)
	}

	poor := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(-3000)), owes("visa", domain.TypeCreditCard, 0, 0, 100)}, months(0, 2, 1000, 1000)...).page(t)
	if s := poor.Shocks; s[0].Sizes[0].Case != health.NoCash || s[1].Sizes[0].Case != health.Owes || s[1].Sizes[0].Interest != nil || s[2].Sizes[0].Case != health.OwesNothing {
		t.Errorf("without cash %+v", s)
	}
	idle := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(1))}).page(t)
	if idle.Shocks != nil || idle.Basis != (health.Basis{Income: none, Spending: none, Cash: usd(1), Owed: none}) {
		t.Errorf("without records %+v", idle)
	}
}

func TestSpendingMoreThanComesIn(t *testing.T) {
	accounts := []domain.Account{holds("checking", domain.TypeChecking, usd(90000)), owes("car", domain.TypeLoan, 900, 100, 0)}
	over := household(t, accounts, months(0, 2, 1000, 1500)...).page(t)
	if k := over.Kept; over.Score.Deducted != 15 || over.Score.Gap != health.KeptFactor || k.Case != health.Overspends || k.Left != usd(500) || k.Percent != 0 || *k.Short != usd(700) {
		t.Errorf("%+v, %+v", over.Score, k)
	}
	if over.Factors[0].Kind != health.KeptFactor || over.Factors[0].Rating != health.NoPoints {
		t.Errorf("%+v", over.Factors)
	}
	// Losing the income altogether must not raise the score.
	nothing := household(t, accounts, months(0, 2, 0, 1500)...).page(t)
	if nothing.Kept.Case != health.NothingIn || nothing.Payments.Case != health.PaysFromNothing || nothing.Payments.Short != nil || nothing.Score.Points >= over.Score.Points {
		t.Errorf("%+v, %+v, %+v", nothing.Score, nothing.Kept, nothing.Payments)
	}
	free := household(t, accounts[:1], months(0, 2, 1000, 500)...).page(t)
	if free.Payments.Case != health.NoDebts || free.Payments.Debts != nil || free.Score.Points != 100 || free.Change.Way != health.Same {
		t.Errorf("%+v, %+v, %+v", free.Score, free.Payments, free.Change)
	}
}

func TestWhatDoesNotCountSaysWhy(t *testing.T) {
	checking := holds("checking", domain.TypeChecking, usd(100))
	yen := holds("yen", domain.TypeChecking, money.New(100, "JPY"))
	for name, c := range map[string]struct {
		accounts     []domain.Account
		transactions []domain.Transaction
		kind         health.FactorKind
		want         health.NotCounted
	}{
		"no records":     {[]domain.Account{checking}, nil, health.KeptFactor, health.NotCounted{Reason: health.NoMonth}},
		"nothing moved":  {[]domain.Account{checking}, []domain.Transaction{paid("old", on(-6, 1), usd(1), "")}, health.KeptFactor, health.NotCounted{Reason: health.NothingMoved}},
		"nothing spent":  {[]domain.Account{checking}, []domain.Transaction{paid("pay", on(2, 1), usd(1), "")}, health.ReserveFactor, health.NotCounted{Reason: health.NoSpending}},
		"no payment":     {[]domain.Account{checking, owes("car", domain.TypeLoan, 1, 0, 0)}, months(2, 2, 2, 1), health.PaymentsFactor, health.NotCounted{Reason: health.NoPayments}},
		"no budget":      {[]domain.Account{checking}, nil, health.BudgetsFactor, health.NotCounted{Reason: health.NoBudgets}},
		"no card":        {[]domain.Account{checking}, nil, health.CardsFactor, health.NotCounted{Reason: health.NoCards}},
		"one card":       {[]domain.Account{owes("visa", domain.TypeCreditCard, 1, 1, 0)}, nil, health.CardsFactor, health.NotCounted{Reason: health.NoLimits, AccountID: "visa"}},
		"two cards":      {[]domain.Account{owes("visa", domain.TypeCreditCard, 1, 1, 0), owes("amex", domain.TypeCreditCard, 1, 1, 0)}, nil, health.CardsFactor, health.NotCounted{Reason: health.NoLimits}},
		"more owed":      {[]domain.Account{checking, owes("car", domain.TypeLoan, 900, 1, 0)}, months(-3, 2, 1, 1), health.WorthFactor, health.NotCounted{Reason: health.Below, Day: on(-2, 1)}},
		"no rate":        {[]domain.Account{yen}, months(2, 2, 1, 1), health.ReserveFactor, health.NotCounted{Reason: health.NoRate, Missing: []string{"JPY"}}},
		"no rate, worth": {[]domain.Account{yen}, nil, health.WorthFactor, health.NotCounted{Reason: health.NoRate, Missing: []string{"JPY"}, Day: on(-2, 1)}},
	} {
		if name == "no rate" {
			c.transactions = []domain.Transaction{{ID: "a", AccountID: "yen", Date: on(2, 1), Amount: money.New(-1, "JPY")}}
		}
		h := household(t, c.accounts, c.transactions...)
		got, ok := kinds(h.page(t).NotCounted).has(c.kind)
		if c.want.Kind = c.kind; !ok || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, %t", name, got, ok)
		}
	}
}

func TestABudgetListThatCannotBeReadIsNoFailedPage(t *testing.T) {
	h := family(t)
	h.Store.Write(t, kernel.Budgets.Table(), "food", `{`)
	h.Unreadable("a budget is damaged")
	page := h.page(t)
	if n, ok := kinds(page.NotCounted).has(health.BudgetsFactor); !ok || n.Reason != health.Unread || page.Score == nil {
		t.Errorf("%+v", page)
	}
}

func TestTheFirstScoreWaitsForAWholeMonth(t *testing.T) {
	accounts := []domain.Account{holds("checking", domain.TypeChecking, usd(100)), owes("visa", domain.TypeCreditCard, 10, 5, 100)}
	h := household(t, accounts, paid("a", on(3, 1), usd(50), ""), paid("b", on(3, 2), usd(-20), "food"))
	page := h.page(t)
	if page.Score != nil || !page.Ready.Equal(on(4, 1)) || page.Months != nil || page.History != nil || page.Change != (health.Change{}) {
		t.Errorf("%+v", page)
	}
	if len(page.Factors) != 1 || page.Factors[0].Kind != health.CardsFactor || page.Factors[0].Percent != 100 || page.Factors[0].Rating != health.OnTarget {
		t.Errorf("%+v", page.Factors)
	}
	h.Clock.Set(on(4, 1).Add(12 * time.Hour))
	if page = h.page(t); page.Score == nil || !page.Ready.IsZero() {
		t.Errorf("a month later: %+v", page.Score)
	}
	// Records that began during the month do not make it a whole one.
	if page = household(t, accounts, paid("a", on(3, 5), usd(50), "")).page(t); !page.Ready.Equal(on(5, 1)) {
		t.Errorf("ready on %v", page.Ready)
	}
	if page = household(t, accounts[:1]).page(t); page.Score != nil || !page.Ready.IsZero() {
		t.Errorf("waiting does not help: %v", page.Ready)
	}
}

func TestNetWorthOverSixMonths(t *testing.T) {
	for change, want := range map[int64]health.Worth{
		120: {Way: health.Up, Percent: 1200}, 50: {Way: health.Up, Percent: 500}, 49: {Way: health.Up, Percent: 490},
		0: {Way: health.Same}, -101: {Way: health.Down, Percent: 1010},
	} {
		transactions := append(months(-3, 2, 100, 100), paid("change", on(1, 10), usd(change), ""))
		page := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(1000))}, transactions...).page(t)
		want.Day, want.Before, want.Now = on(-2, 1), usd(1000), usd(1000+change)
		got := *page.Worth
		if (got.Short != nil) != (change < 50) || got.Short != nil && *got.Short != usd(50-change) {
			t.Errorf("%d: short of %v", change, got.Short)
		}
		if got.Short = nil; got != want {
			t.Errorf("%d: %+v", change, got)
		}
	}
}

func TestCategoriesThatCostMoreThanUsual(t *testing.T) {
	list := months(-8, 2, 3000, 100)
	for month := time.Month(0); month <= 2; month++ {
		list = append(list, paid(fmt.Sprint("out", month), on(month, 9), usd(-60), "out"), paid(fmt.Sprint("fun", month), on(month, 9), usd(-19), "fun"))
	}
	account := []domain.Account{holds("checking", domain.TypeChecking, usd(100))}
	page := household(t, account, list...).page(t)
	want := []health.Habit{{CategoryID: "food", Name: "Food", Recent: usd(160), Usual: usd(100), From: on(0, 1), To: on(2, 28)}}
	if !reflect.DeepEqual(page.Kept.Higher, want) {
		t.Errorf("%+v", page.Kept.Higher)
	}
	if page = household(t, account, months(-2, 2, 3000, 100)...).page(t); page.Kept.Higher != nil {
		t.Errorf("five months: %+v", page.Kept.Higher)
	}
	// An even number of months has a median between two of them.
	even := household(t, account, append(months(-3, -1, 3000, 100), months(0, 2, 3000, 201)...)...).page(t)
	if h := even.Kept.Higher; len(h) != 1 || h[0].Usual.Amount != 15050 || h[0].Recent != usd(201) {
		t.Errorf("six months: %+v", h)
	}
}

func TestEarlierScoresComeFromTheRecords(t *testing.T) {
	accounts := []domain.Account{holds("checking", domain.TypeChecking, usd(1000))}
	list := append(append(months(-12, 1, 1000, 900), months(2, 2, 1000, 3000)...), paid("bonus", on(3, 2), usd(20000), ""))
	h := household(t, accounts, list...)
	page := h.page(t)
	if n := len(page.History); n != 12 || !page.History[0].Day.Equal(on(-8, 30)) || !page.History[n-1].Day.Equal(on(3, 18)) || page.History[n-1].Points != page.Score.Points {
		t.Fatalf("%+v", page.History)
	}
	before := page.History[10]
	if !before.Day.Equal(on(2, 28)) || page.Change.Points != max(page.Score.Points-before.Points, before.Points-page.Score.Points) || page.Change.Points == 0 || (page.Change.Way == health.Up) != (page.Score.Points > before.Points) {
		t.Errorf("%+v after %+v", page.Change, before)
	}
	if was := page.History[9].Points; was <= before.Points {
		t.Errorf("a month of overspending took the score from %d to %d", was, before.Points)
	}
}

// The opening balance of a card and a budget say something about every earlier day, but no score is from
// before the first whole month of records.
func TestNoScoreIsFromBeforeTheRecordsBegan(t *testing.T) {
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(2000)), owes("visa", domain.TypeCreditCard, 100, 5, 1000)},
		paid("first", on(3, 18), usd(-20), "food"))
	kerneltest.Seed(t, h.Fixture, kernel.Budgets, domain.Budget{ID: "food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(500)})
	for _, today := range []time.Time{on(3, 18), on(4, 30)} {
		h.Clock.Set(today.Add(12 * time.Hour))
		page := h.page(t)
		if len(page.Factors) != 2 || page.Score != nil || page.History != nil || page.Change != (health.Change{}) {
			t.Errorf("%v: %+v, %+v, %+v from %d factors", today, page.Score, page.History, page.Change, len(page.Factors))
		}
	}
	h.Clock.Set(on(5, 1).Add(12 * time.Hour))
	page := h.page(t)
	if len(page.History) != 2 || !page.History[0].Day.Equal(on(4, 30)) || !page.History[1].Day.Equal(on(5, 1)) || page.Change.Way == health.NotCompared {
		t.Errorf("after the first whole month: %+v, %+v", page.History, page.Change)
	}
}

func TestAmountsWithoutARateAreNamed(t *testing.T) {
	accounts := []domain.Account{holds("checking", domain.TypeChecking, usd(100)), holds("yen", domain.TypeSavings, money.New(5000, "JPY"))}
	page := household(t, accounts, months(2, 2, 100, 50)...).page(t)
	if !slices.Equal(page.Missing, []string{"JPY"}) || page.Reserve.Cash != usd(150) {
		t.Errorf("%v, %+v", page.Missing, page.Reserve)
	}
	for _, factor := range page.Factors {
		if named := len(factor.Missing) > 0; named != (factor.Kind == health.ReserveFactor) {
			t.Errorf("%+v", factor)
		}
	}
}

func TestBillShockIncludesMissingCardCurrencies(t *testing.T) {
	accounts := []domain.Account{
		holds("checking", domain.TypeChecking, usd(500)),
		owes("visa", domain.TypeCreditCard, 100, 18, 1000),
		{ID: "jpy-card", Name: "JPY Card", Type: domain.TypeCreditCard, Currency: "JPY", OpeningBalance: money.New(50000, "JPY")},
	}
	page := household(t, accounts, months(2, 2, 1000, 800)...).page(t)
	i := slices.IndexFunc(page.Shocks, func(s health.Shock) bool { return s.Kind == health.Bill })
	if i < 0 {
		t.Fatal("missing Bill shock")
	}
	if !slices.Contains(page.Shocks[i].Missing, "JPY") {
		t.Errorf("Bill shock Missing = %v, want JPY included", page.Shocks[i].Missing)
	}
}

// What goes wrong says which money it leaves out, and only where that money plays a part.
func TestShocksNameWhatTheyLeaveOut(t *testing.T) {
	checking := holds("checking", domain.TypeChecking, usd(100))
	yen, visa := holds("yen", domain.TypeSavings, money.New(5000, "JPY")), owes("visa", domain.TypeCreditCard, 100, 10, 1000)
	foreign := owes("jcb", domain.TypeCreditCard, 0, 0, 0)
	foreign.Currency, foreign.OpeningBalance, foreign.MinPayment, foreign.CreditLimit = "JPY", money.New(-9000, "JPY"), money.Money{}, money.New(90000, "JPY")
	for name, c := range map[string]struct {
		accounts []domain.Account
		want     map[health.ShockKind][]string
	}{
		"cash": {[]domain.Account{checking, yen, visa}, map[health.ShockKind][]string{health.PayCut: {"JPY"}, health.Bill: {"JPY"}, health.Rates: nil}},
		"card": {[]domain.Account{checking, visa, foreign}, map[health.ShockKind][]string{health.PayCut: nil, health.Bill: nil, health.Rates: {"JPY"}}},
	} {
		page := household(t, c.accounts, months(2, 2, 100, 50)...).page(t)
		if len(page.Shocks) != 3 {
			t.Errorf("%s: %+v", name, page.Shocks)
		}
		for _, shock := range page.Shocks {
			if !slices.Equal(shock.Missing, c.want[shock.Kind]) {
				t.Errorf("%s: %s leaves out %v", name, shock.Kind, shock.Missing)
			}
		}
	}
}

func TestBillsAreThoseOfBills(t *testing.T) {
	card := owes("visa", domain.TypeCreditCard, 1000, 50, 2000)
	card.DueDayOfMonth = 25
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(3000)), card}, months(0, 2, 5000, 4000)...)
	kerneltest.Seed(t, h.Fixture, kernel.Recurring,
		domain.Recurring{ID: "rent", Label: "Rent", Amount: usd(-1200), Cadence: domain.CadenceMonthly, NextDue: on(4, 1)},
		domain.Recurring{ID: "news", Label: "News", Amount: money.New(-900, "JPY"), Cadence: domain.CadenceMonthly, NextDue: on(4, 1)},
		domain.Recurring{ID: "pay", Label: "Pay", Amount: usd(5000), Cadence: domain.CadenceMonthly, NextDue: on(4, 1)})
	page := h.page(t)
	// The rent, and the payment of the card that no bill covers.
	if b := page.Kept.Bills; b.Amount != usd(1250) || !slices.Equal(b.Missing, []string{"JPY"}) || !slices.Equal(page.Missing, b.Missing) {
		t.Errorf("%+v, %v", b, page.Missing)
	}
}

func TestWhoMayOnlyLookSeesEverything(t *testing.T) {
	h := family(t)
	h.Identity.Become(domain.RoleViewer)
	if page := h.page(t); page.CanEdit || page.Score == nil {
		t.Errorf("%+v", page)
	}
	empty := household(t, []domain.Account{{ID: "old", Name: "Old", Archived: true, Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"}}).page(t)
	if !empty.Empty || !empty.Today.Equal(on(3, 18)) || !empty.CanEdit || empty.NotCounted != nil {
		t.Errorf("%+v", empty)
	}
}

// tried checks what holds for every trial.
func tried(t *testing.T, page health.Page, trial health.Trial) {
	t.Helper()
	first := trial.Stops[0]
	if first.Points != page.Score.Points || first.Band != page.Score.Band || first.Deducted != page.Score.Deducted || first.Amount != nil || len(trial.Stops) < 2 || len(trial.Stops) > 13 {
		t.Errorf("%s starts with %+v", trial.Kind, first)
	}
	before := -1
	for _, stop := range trial.Stops {
		sum, of, own := 0, 0, 0
		for i, part := range stop.Parts {
			sum, of = sum+part.Points, of+part.Of
			if part.Kind != page.Factors[i].Kind {
				t.Errorf("%s: part %d is %s", trial.Kind, i, part.Kind)
			}
			if part.Kind == trial.Kind {
				own = part.Of - part.Points
			}
		}
		if sum-stop.Deducted != stop.Points || of != 100 || stop.Points < before {
			t.Errorf("%s: %d of %d less %d are not %d, after %d", trial.Kind, sum, of, stop.Deducted, stop.Points, before)
		}
		if before = stop.Points; stop.Value == trial.Stops[len(trial.Stops)-1].Value && own != 0 {
			t.Errorf("%s ends without %d of its points", trial.Kind, own)
		}
		if stop.Amount != nil && stop.Amount.IsNegative() {
			t.Errorf("%s takes %v", trial.Kind, stop.Amount)
		}
	}
	short := map[health.FactorKind]*money.Money{}
	if page.Kept != nil {
		short[health.KeptFactor] = page.Kept.Short
	}
	if page.Reserve != nil {
		short[health.ReserveFactor] = page.Reserve.Short
	}
	if page.Payments != nil {
		short[health.PaymentsFactor] = page.Payments.Short
	}
	if page.Cards != nil {
		short[health.CardsFactor] = page.Cards.Short
	}
	if page.Worth != nil {
		short[health.WorthFactor] = page.Worth.Short
	}
	if good := trial.Stops[trial.Good]; !reflect.DeepEqual(good.Amount, short[trial.Kind]) {
		t.Errorf("%s is good with %v, and short of %v", trial.Kind, good.Amount, short[trial.Kind])
	}
}

func TestOneChange(t *testing.T) {
	page := family(t).page(t)
	got := map[health.FactorKind]health.Trial{}
	for _, trial := range page.Trials {
		got[trial.Kind] = trial
	}
	cards := got[health.CardsFactor]
	if last := cards.Stops[len(cards.Stops)-1]; cards.Good != 2 || last.Value != 1000 || *last.Amount != usd(1800) || *cards.Stops[1].Amount != usd(50) || *cards.Stops[2].Amount != usd(400) {
		t.Errorf("cards: %+v", cards)
	}
	if len(got[health.BudgetsFactor].Stops) != 2 {
		t.Errorf("budgets: %+v", got[health.BudgetsFactor])
	}

	// With more going out than coming in, the deduction goes away as soon as no more does.
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(9000))}, months(0, 2, 1000, 1500)...)
	page = h.page(t)
	at := slices.IndexFunc(page.Trials, func(x health.Trial) bool { return x.Kind == health.KeptFactor })
	if at < 0 {
		t.Fatalf("no trial: %+v", page.Trials)
	}
	stops := page.Trials[at].Stops
	if stops[0].Value != -5000 || stops[0].Deducted != 15 || stops[1].Value != 0 || stops[1].Deducted != 0 || *stops[1].Amount != usd(500) || page.Trials[at].Good != len(stops)-1 {
		t.Errorf("%+v", stops)
	}

	// Without income no amount alone would move what is kept or paid.
	h = household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(9000)), owes("car", domain.TypeLoan, 9000, 400, 0)}, months(0, 2, 0, 1500)...)
	for _, trial := range h.page(t).Trials {
		if trial.Kind == health.KeptFactor || trial.Kind == health.PaymentsFactor {
			t.Errorf("%+v", trial)
		}
	}
}

// A loan without a smallest payment showed "no payment is known", although Bills, Loans and Debt all counted the
// bill that pays it.
func TestADebtWithoutASmallestPaymentTakesItsBill(t *testing.T) {
	for name, c := range map[string]struct {
		least   int64
		bills   []domain.Recurring
		month   int64
		missing string
	}{
		"the bill":                         {0, []domain.Recurring{{ID: "b", Amount: usd(-700), Cadence: domain.CadenceMonthly}}, 700, ""},
		"two bills":                        {0, []domain.Recurring{{ID: "b", Amount: usd(-300), Cadence: domain.CadenceMonthly}, {ID: "c", Amount: usd(-120), Cadence: domain.CadenceWeekly}}, 820, ""},
		"the smallest payment when saved":  {620, []domain.Recurring{{ID: "b", Amount: usd(-700), Cadence: domain.CadenceMonthly}}, 620, ""},
		"a bill without an exchange rate":  {0, []domain.Recurring{{ID: "b", Amount: money.New(-900, "JPY"), Cadence: domain.CadenceMonthly}}, 0, "JPY"},
		"a yearly bill is extra, so none":  {0, []domain.Recurring{{ID: "b", Amount: usd(-700), Cadence: domain.CadenceYearly}}, 0, ""},
		"a bill that is paused, so nobody": {0, []domain.Recurring{{ID: "b", Amount: usd(-700), Cadence: domain.CadenceMonthly, Paused: true}}, 0, ""},
	} {
		t.Run(name, func(t *testing.T) {
			h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(3000)), owes("car", domain.TypeLoan, 9000, c.least, 0)}, months(0, 2, 5000, 4000)...)
			for i := range c.bills {
				c.bills[i].Label, c.bills[i].AccountID, c.bills[i].PaysAccountID, c.bills[i].NextDue = "Car", "checking", "car", on(4, 1)
			}
			kerneltest.Seed(t, h.Fixture, kernel.Recurring, c.bills...)
			page := h.page(t)
			if c.month == 0 {
				not, ok := kinds(page.NotCounted).has(health.PaymentsFactor)
				want := health.NotCounted{Kind: health.PaymentsFactor, Reason: health.NoPayments}
				if c.missing != "" {
					want.Reason, want.Missing = health.NoRate, []string{c.missing}
				}
				if !ok || not.Reason != want.Reason || !slices.Equal(not.Missing, want.Missing) {
					t.Errorf("not counted as %+v, want %+v", not, want)
				}
				return
			}
			if page.Payments == nil || page.Payments.Month != usd(c.month) || page.Payments.Percent != int(c.month*100/5000)*100 {
				t.Errorf("%+v, want $%d a month", page.Payments, c.month)
			}
		})
	}
}
