// SPDX-License-Identifier: MIT

package healthscore

import (
	"errors"
	"math"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func on(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

var today = on(2026, 12, 22)

func usd(major int64) money.Money { return money.New(major*100, "USD") }

func entry(account string, day time.Time, major int64) domain.Transaction {
	return domain.Transaction{AccountID: account, Date: day, Amount: usd(major), CategoryID: "food"}
}

func paid(from, to string, day time.Time, major int64) domain.Transaction {
	t := entry(from, day, -major)
	t.TransferAccountID = to
	return t
}

func bank(major int64) domain.Account {
	return domain.Account{ID: "bank", Name: "Bank", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(major)}
}

func owing(id string, kind domain.AccountType, major, payment, limit int64) domain.Account {
	return domain.Account{ID: id, Name: id, Type: kind, Class: domain.ClassLiability, LiabilitySign: domain.LiabilityNegativeOwed,
		Currency: "USD", OpeningBalance: usd(-major), MinPayment: usd(payment), CreditLimit: usd(limit)}
}

func household(accounts []domain.Account, txns ...domain.Transaction) Records {
	return Records{Accounts: accounts, View: budgeting.ViewInput{Transactions: txns, Rates: currency.Rates{Base: "USD"}, Base: "USD"}}
}

// months books the same income and spending in the three months before December.
func months(in, out int64) []domain.Transaction {
	var txns []domain.Transaction
	for month := time.September; month <= time.November; month++ {
		txns = append(txns, entry("bank", on(2026, month, 1), in), entry("bank", on(2026, month, 2), -out))
	}
	return txns
}

func TestMeasureKeptMatchesMeasureOn(t *testing.T) {
	cases := []struct {
		name   string
		rec    Records
		day    time.Time
		closed bool
	}{
		{"normal", household([]domain.Account{bank(5000)}, months(4000, 3000)...), today, false},
		{"closed", household([]domain.Account{bank(5000)}, months(4000, 3000)...), on(2026, 11, 30), true},
		{"no month", household([]domain.Account{bank(6100)}, entry("bank", on(2026, 11, 28), -100)), today, false},
		{"overspent", household([]domain.Account{bank(9000)}, months(3000, 3020)...), today, false},
		{"no income", household([]domain.Account{bank(18000)}, months(0, 3000)...), today, false},
		{"nothing moved", household([]domain.Account{bank(1000)}), today, false},
		{"no rate", household([]domain.Account{bank(5000)}, domain.Transaction{AccountID: "bank", Date: on(2026, 11, 1), Amount: money.New(1000, "EUR"), CategoryID: "food"}), today, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want := MeasureOn(tc.rec, tc.day, tc.closed)
			got := MeasureKept(tc.rec, tc.day, tc.closed)
			if !reflect.DeepEqual(got.Kept, want.Kept) || got.Left != want.Left || got.Typical.Income != want.Typical.Income ||
				got.Typical.Spending != want.Typical.Spending || got.Typical.Cost != want.Typical.Cost ||
				!slices.Equal(got.Typical.Missing, want.Typical.Missing) {
				t.Fatalf("MeasureKept = (%+v, %+v, %+v), want (%+v, %+v, %+v)", got.Kept, got.Left, got.Typical, want.Kept, want.Left, want.Typical)
			}
		})
	}
}

func TestAMonthIsNotAThirdOfAMonth(t *testing.T) {
	r := household([]domain.Account{bank(5000), owing("car", domain.TypeLoan, 9000, 400, 0)}, entry("bank", on(2026, 11, 1), 4000), entry("bank", on(2026, 11, 2), -3000))
	m := MeasureOn(r, today, false)
	if m.Reserve.Value != 20 || m.Reserve.Met || m.Cash != usd(6000) || m.Payments.Value != 10 || !m.Payments.Met || m.Kept.Value != 25 || !m.Kept.Met {
		t.Errorf("reserve %+v, payments %+v, kept %+v", m.Reserve, m.Payments, m.Kept)
	}
	// Records that begin on the 28th say nothing about November.
	r = household([]domain.Account{bank(6100)}, entry("bank", on(2026, 11, 28), -100))
	if m = MeasureOn(r, today, false); m.Reserve.Why != NoMonth || m.Kept.Why != NoMonth || m.Payments.Why != NoMonth {
		t.Errorf("after three days: %+v", m)
	}
}

func TestLosingAllIncomeLowersTheScore(t *testing.T) {
	before := MeasureOn(household([]domain.Account{bank(13500)}, months(3000, 4500)...), today, false)
	after := MeasureOn(household([]domain.Account{bank(18000)}, months(0, 3000)...), today, false)
	was, is := Evaluate(before.Inputs(true)), Evaluate(after.Inputs(true))
	if !was.NegativeCashFlow || !is.NegativeCashFlow || before.Left != usd(-1500) || after.Left != usd(-3000) {
		t.Errorf("before %+v, after %+v", was, is)
	}
	if savings := is.Factors[0]; !savings.Applicable || savings.Score != 0 || savings.Value != "no income" {
		t.Errorf("savings %+v", savings)
	}
	// Without debts there is nothing to pay; with one there is nothing to pay it from.
	if debt := is.Factors[2]; !debt.Applicable || debt.Score != 100 {
		t.Errorf("no debts %+v", debt)
	}
	r := household([]domain.Account{bank(18000), owing("car", domain.TypeLoan, 9000, 400, 0)}, months(0, 3000)...)
	if debt := Evaluate(MeasureOn(r, today, false).Inputs(true)).Factors[2]; !debt.Applicable || debt.Score != 0 || debt.TargetMet {
		t.Errorf("a debt %+v", debt)
	}
	// $20 too much is too much, also when it is less than a percent.
	if m := MeasureOn(household([]domain.Account{bank(9000)}, months(3000, 3020)...), today, false); m.Kept.Value != -1 || !Evaluate(m.Inputs(true)).NegativeCashFlow {
		t.Errorf("a small shortfall: %+v", m.Kept)
	}
}

func TestCards(t *testing.T) {
	for name, tc := range map[string]struct {
		cards []domain.Account
		value int
		met   bool
		why   Reason
	}{
		"in use":             {[]domain.Account{owing("card", domain.TypeCreditCard, 2100, 0, 5000)}, 42, false, ""},
		"overpaid":           {[]domain.Account{owing("card", domain.TypeCreditCard, -400, 0, 1000)}, 0, true, ""},
		"one pays not other": {[]domain.Account{owing("a", domain.TypeCreditCard, -400, 0, 1000), owing("b", domain.TypeCreditCard, 1000, 0, 1000)}, 50, false, ""},
		"just above":         {[]domain.Account{owing("card", domain.TypeCreditCard, 3001, 0, 10000)}, 31, false, ""},
		"at the target":      {[]domain.Account{owing("card", domain.TypeCreditCard, 3000, 0, 10000)}, 30, true, ""},
		"tiny balance":       {[]domain.Account{owing("card", domain.TypeCreditCard, 1, 0, 10000)}, 1, true, ""},
		"just over limit":    {[]domain.Account{owing("card", domain.TypeCreditCard, 10001, 0, 10000)}, 101, false, ""},
		"no limit":           {[]domain.Account{owing("card", domain.TypeCreditCard, 3000, 0, 0)}, 0, false, NoLimits},
		"none":               {nil, 0, false, NoCards},
	} {
		m := MeasureOn(household(tc.cards), today, false)
		if m.Cards.Value != tc.value || m.Cards.Met != tc.met || m.Cards.Why != tc.why || len(m.Lines) != len(tc.cards) {
			t.Errorf("%s: %+v", name, m.Cards)
		}
	}
}

func TestWhatIsPlannedIsNotThere(t *testing.T) {
	r := household([]domain.Account{bank(2000)}, append(months(3000, 3000), entry("bank", on(2026, 12, 25), 4000))...)
	if m := MeasureOn(r, today, false); m.Cash != usd(2000) || m.Reserve.Value != 6 || len(m.Funds) != 1 {
		t.Errorf("%+v", m)
	}
}

func TestLoanPaymentsAreCovered(t *testing.T) {
	txns := months(4000, 2500)
	for month := time.September; month <= time.November; month++ {
		txns = append(txns, paid("bank", "home", on(2026, month, 3), 1500))
	}
	m := MeasureOn(household([]domain.Account{bank(12000), owing("home", domain.TypeMortgage, 300000, 1500, 0)}, txns...), today, false)
	if m.Reserve.Value != 30 || !m.Reserve.Met || m.Typical.Cost != usd(4000) || m.Typical.Spending != usd(2500) {
		t.Errorf("%+v, a month %+v", m.Reserve, m.Typical)
	}
}

func budget(id string, limit int64) domain.Budget {
	return domain.Budget{ID: id, Name: id, CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(limit)}
}

func TestBudgetsKept(t *testing.T) {
	tracks, saves, later := budget("tracks", 0), budget("saves", 500), budget("later", 1)
	tracks.TrackingOnly, saves.Direction, later.EffectiveFrom = true, domain.DirectionSave, on(2027, 1, 1)
	r := household([]domain.Account{bank(0)}, entry("bank", on(2026, 11, 5), -300), entry("bank", on(2026, 12, 5), -138), entry("bank", on(2026, 12, 30), -900))
	r.Budgets = []domain.Budget{budget("tight", 100), tracks, saves, later}
	m := MeasureOn(r, today, false)
	if m.Budgets.Value != 0 || m.Budgets.Met || m.Held != 0 || m.Limited != 1 || len(m.Over) != 1 || m.Over[0].Amount != usd(38) || m.Prior {
		t.Errorf("%+v, %d of %d, over %+v", m.Budgets, m.Held, m.Limited, m.Over)
	}
	// The month has just started: November is what can be judged.
	r.Budgets = []domain.Budget{budget("tight", 100), budget("wide", 900)}
	if m = MeasureOn(r, on(2026, 12, 2), false); !m.Prior || m.Month.Month() != time.November || m.Over[0].Amount != usd(200) || m.Budgets.Value != 50 {
		t.Errorf("in the first days: %+v, over %+v", m.Budgets, m.Over)
	}
	if got := m.Inputs(true).BudgetAdherenceWindow; got != WindowPriorPeriod {
		t.Errorf("window %v", got)
	}
	if m = MeasureOn(r, on(2026, 11, 30), true); m.Prior || m.Held != 1 || m.Limited != 2 {
		t.Errorf("November when it was over: %+v", m.Budgets)
	}
	r.Budgets = []domain.Budget{tracks}
	if m = MeasureOn(r, today, false); m.Budgets.Why != NoBudgets {
		t.Errorf("without limits: %+v", m.Budgets)
	}
}

func TestNetWorthOverSixMonths(t *testing.T) {
	first := entry("bank", on(2026, 7, 1), 0)
	for name, tc := range map[string]struct {
		open, move int64
		from       time.Time
		value      int
		met        bool
		why        Reason
	}{
		"up":           {10000, 310, on(2026, 6, 1), 31, false, ""},
		"almost":       {10000, 496, on(2026, 6, 1), 49, false, ""},
		"good":         {10000, 500, on(2026, 6, 1), 50, true, ""},
		"down":         {10000, -4000, on(2026, 6, 1), -400, false, ""},
		"below":        {-10, 500, on(2026, 6, 1), 0, false, Below},
		"no such time": {10000, 500, on(2026, 7, 2), 0, false, Short},
	} {
		first.Date = tc.from
		m := MeasureOn(household([]domain.Account{bank(tc.open)}, first, entry("bank", on(2026, 7, 2), tc.move), entry("bank", on(2026, 12, 23), 9999)), today, false)
		if m.Worth.Value != tc.value || m.Worth.Met != tc.met || m.Worth.Why != tc.why || !m.Since.Equal(on(2026, 7, 1)) {
			t.Errorf("%s: %+v since %v", name, m.Worth, m.Since)
		}
	}
}

func TestMissingRatesAreNamed(t *testing.T) {
	francs := owing("chf", domain.TypeCreditCard, 0, 0, 0)
	francs.Currency, francs.OpeningBalance, francs.MinPayment, francs.CreditLimit = "CHF", money.New(-500, "CHF"), money.New(5, "CHF"), money.New(1000, "CHF")
	savings := bank(100)
	savings.ID, savings.Currency, savings.OpeningBalance = "saved", "CHF", money.New(100, "CHF")
	shop := entry("chf", on(2026, 10, 5), 0)
	shop.Amount = money.New(-700, "CHF")
	r := household([]domain.Account{bank(6000), savings, francs, owing("card", domain.TypeCreditCard, 100, 10, 1000)}, append(months(4000, 3000), shop)...)
	foreign := budget("foreign", 1)
	foreign.Limit = money.New(100, "CHF")
	r.Budgets = []domain.Budget{budget("home", 9000), foreign}
	m := MeasureOn(r, today, false)
	for name, measure := range map[string]Measure{"kept": m.Kept, "reserve": m.Reserve, "payments": m.Payments, "budgets": m.Budgets, "cards": m.Cards, "worth": m.Worth} {
		if !slices.Equal(measure.Missing, []string{"CHF"}) {
			t.Errorf("%s: %+v", name, measure)
		}
		if name != "worth" && measure.Why != "" {
			t.Errorf("%s does not count: %+v", name, measure)
		}
	}
	if got := Evaluate(m.Inputs(true)); got.ApplicableCount != 5 {
		t.Errorf("with the rest: %+v", got)
	}
	strict := m.Inputs(false)
	if got := Evaluate(strict); got.ApplicableCount != 0 || !errors.Is(strict.Unavailable["savings"], currency.ErrUnknownRate) {
		t.Errorf("without a word: %+v", got)
	}
	// Nothing is left without the amounts in francs.
	r = household([]domain.Account{savings, francs}, shop)
	r.View.Transactions[0].Date = on(2026, 9, 1)
	r.Budgets = []domain.Budget{foreign}
	m = MeasureOn(r, today, false)
	for name, measure := range map[string]Measure{"kept": m.Kept, "reserve": m.Reserve, "payments": m.Payments, "budgets": m.Budgets, "cards": m.Cards, "worth": m.Worth} {
		if measure.Why != NoRate {
			t.Errorf("%s: %+v", name, measure)
		}
	}
}

func TestOneFigureFailsAlone(t *testing.T) {
	broken := owing("broken", domain.TypeCreditCard, 0, 0, 1000)
	broken.OpeningBalance = money.New(math.MinInt64, "USD")
	r := household([]domain.Account{bank(6000), broken}, append(months(4000, 3000), entry("broken", on(2026, 9, 1), -1))...)
	m := MeasureOn(r, today, false)
	if m.Cards.Why != Unread || m.Payments.Why != Unread || m.Kept.Why != "" || m.Reserve.Why != "" {
		t.Errorf("%+v", m)
	}
	if in := m.Inputs(true); in.Unavailable["utilization"] == nil || !errors.Is(in.Unavailable["debt"], money.ErrOverflow) {
		t.Errorf("%+v", in.Unavailable)
	}
	huge := months(1, 1)
	for i := range huge {
		huge[i].Amount = money.New(math.MaxInt64, "USD")
	}
	if m = MeasureOn(household([]domain.Account{bank(0)}, huge...), today, false); m.Kept.Why != Unread || m.Reserve.Why != Unread || m.Payments.Why != Unread {
		t.Errorf("too large: %+v", m)
	}
}

// A figure that says nothing leaves the score, and one that says "nothing" counts.
func TestWhyAFigureSaysNothing(t *testing.T) {
	car := owing("car", domain.TypeLoan, 9000, 0, 0)
	moved := []domain.Transaction{paid("bank", "savings", on(2026, 11, 1), 100)}
	m := MeasureOn(household([]domain.Account{bank(500), car}, moved...), today, false)
	if m.Kept.Why != NothingMoved || m.Reserve.Why != NoSpending || m.Payments.Why != NoPayments {
		t.Errorf("a month without income or spending: %+v", m)
	}
	r := Evaluate(m.Inputs(true))
	if r.Factors[0].Applicable || r.Factors[2].Applicable || r.NegativeCashFlow {
		t.Errorf("debts without a payment read as no debts: %+v", r.Factors)
	}
	car.MinPayment = usd(400)
	if m = MeasureOn(household([]domain.Account{bank(500), car}, moved...), today, false); m.Payments.Why != "" || m.Payments.Met {
		t.Errorf("a payment and nothing to pay it from: %+v", m.Payments)
	}
	if debt := Evaluate(m.Inputs(true)).Factors[2]; !debt.Applicable || debt.Score != 0 {
		t.Errorf("a payment and nothing to pay it from: %+v", debt)
	}
	// Income in yen, which have no rate, is not "nothing came in".
	yen := bank(0)
	yen.ID, yen.Currency, yen.OpeningBalance = "yen", "JPY", money.Zero("JPY")
	pay := entry("yen", on(2026, 11, 3), 1)
	pay.Amount = money.New(5000, "JPY")
	if m = MeasureOn(household([]domain.Account{bank(5000), yen, car}, append(months(0, 3000), pay)...), today, false); m.Kept.Why != NoRate || m.Payments.Why != NoRate {
		t.Errorf("income without a rate: %+v and %+v", m.Kept, m.Payments)
	}
}

func TestNoScoreBeforeAWholeMonth(t *testing.T) {
	r := household([]domain.Account{bank(5000), owing("card", domain.TypeCreditCard, 100, 20, 1000)}, entry("bank", on(2026, 12, 2), -100))
	r.Budgets = []domain.Budget{budget("food", 500)}
	in := MeasureOn(r, today, false).Inputs(true)
	if got := Evaluate(in); !in.TooSoon || got.ApplicableCount < 2 || got.Band != BandNoData || got.Score != 0 || got.Factors[3].Weight != 0 {
		t.Errorf("after three weeks: %+v", got)
	}
}

func TestALittleMoreIsNotNothing(t *testing.T) {
	for cents, want := range map[int64]int{1: 1, 0: 0, -1: -1} {
		grown := entry("bank", on(2026, 12, 2), 0)
		grown.Amount = money.New(cents, "USD")
		r := household([]domain.Account{bank(500000)}, entry("bank", on(2026, 1, 1), 1), grown)
		if m := MeasureOn(r, today, false); m.Worth.Value != want {
			t.Errorf("%d cents more is %d tenths of a percent", cents, m.Worth.Value)
		}
	}
}

func TestBudgetsKeptCountsBillsPaidByTransfer(t *testing.T) {
	accts := []domain.Account{
		bank(10000),
		{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(5000)},
		owing("car", domain.TypeLoan, 15000, 1100, 0),
	}
	cats := []domain.Category{
		{ID: "transport", Name: "Transportation", Kind: domain.KindExpense},
		{ID: "autoloan", Name: "Auto loans", ParentID: "transport", Kind: domain.KindExpense},
		{ID: "food", Name: "Food", Kind: domain.KindExpense},
		{ID: "savcat", Name: "Reserve", Kind: domain.KindExpense},
	}
	rec := []domain.Recurring{
		{ID: "r-car", Label: "Car payment", AccountID: "bank", CategoryID: "autoloan", Amount: usd(-1100), Cadence: domain.CadenceMonthly, NextDue: on(2026, 12, 15), Autopost: true},
		{ID: "r-sav", Label: "Reserve move", AccountID: "bank", CategoryID: "savcat", Amount: usd(-500), Cadence: domain.CadenceMonthly, NextDue: on(2026, 12, 15), Autopost: true},
	}
	txns := []domain.Transaction{
		{ID: "gas", AccountID: "bank", CategoryID: "transport", Date: on(2026, 12, 10), Payee: "Chevron", Amount: money.New(-20514, "USD")},
		{ID: "car-out", AccountID: "bank", TransferAccountID: "car", Date: on(2026, 12, 15), Desc: "Car payment", Amount: usd(-1100), Source: domain.TxnSourceRecurring},
		{ID: "car-in", AccountID: "car", TransferAccountID: "bank", Date: on(2026, 12, 15), Desc: "Car payment", Amount: usd(1100), Source: domain.TxnSourceRecurring},
		// Transfer to savings (non-liability) must not push Reserve over its limit.
		{ID: "sav-out", AccountID: "bank", TransferAccountID: "sav", Date: on(2026, 12, 15), Desc: "Reserve move", Amount: usd(-500)},
		{ID: "sav-in", AccountID: "sav", TransferAccountID: "bank", Date: on(2026, 12, 15), Desc: "Reserve move", Amount: usd(500)},
		{ID: "gro", AccountID: "bank", CategoryID: "food", Date: on(2026, 12, 12), Payee: "Market", Amount: usd(-100)},
	}
	r := Records{
		Accounts: accts,
		Budgets: []domain.Budget{
			{ID: "b-transport", Name: "Transportation", CategoryID: "transport", Period: domain.PeriodMonthly, Limit: usd(1300)},
			{ID: "b-food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(500)},
			{ID: "b-sav", Name: "Reserve", CategoryID: "savcat", Period: domain.PeriodMonthly, Limit: usd(400)},
		},
		View: budgeting.ViewInput{
			Transactions: txns, Categories: cats, Recurring: rec,
			Rates: currency.Rates{Base: "USD"}, Base: "USD",
		},
	}
	check := func(label string, m Measures) {
		t.Helper()
		if m.Limited != 3 || m.Held != 2 {
			t.Fatalf("%s: Limited=%d Held=%d, want 3 and 2 (over=%+v)", label, m.Limited, m.Held, m.Over)
		}
		if len(m.Over) != 1 || m.Over[0].ID != "b-transport" || m.Over[0].Amount != money.New(514, "USD") {
			t.Errorf("%s: Over=%+v, want [{ID:b-transport Amount:$5.14}]", label, m.Over)
		}
	}
	check("MeasureOn", MeasureOn(r, today, false))
	r.PrepareIndex(on(2026, 1, 1))
	series := MeasureSeries(r, []DayPoint{{Day: on(2026, 11, 30), Closed: true}, {Day: today}})
	check("MeasureSeries", series[1])
}
