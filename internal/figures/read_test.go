// SPDX-License-Identifier: MIT

package figures

import (
	"maps"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

func on(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }

func usd(cents int64) money.Money { return money.New(cents, "USD") }

func entry(id, account, category string, date time.Time, amount money.Money) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: account, CategoryID: category, Date: date, Amount: amount, Payee: "Shop"}
}

// records is a household with one of everything.
func records() Records {
	return Records{Data: engineenv.Data{
		Rates:   currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})},
		Members: []domain.Member{{ID: "ann", Name: "Ann"}},
		Accounts: []domain.Account{
			{ID: "cash", Name: "Checking", OwnerID: "ann", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(100_000)},
			{ID: "euro", Name: "Euro", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "EUR", OpeningBalance: money.New(10_000, "EUR")},
			{ID: "card", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: usd(-30_000), CreditLimit: usd(90_000), InterestRateAPR: new(19.99), MinPayment: usd(2_500), DueDayOfMonth: 28},
		},
		Transactions: []domain.Transaction{
			entry("pay", "cash", "work", on(time.December, 1), usd(300_000)),
			entry("food", "cash", "food", on(time.December, 3), usd(-10_001)),
			entry("back", "cash", "food", on(time.December, 5), usd(4_000)),
			entry("trip", "euro", "food", on(time.December, 6), money.New(-1_000, "EUR")),
			entry("later", "cash", "food", on(time.December, 30), usd(-77_700)),
			entry("before", "cash", "food", on(time.November, 28), usd(-5_000)),
		},
		Categories: []domain.Category{{ID: "food", Name: "Food", Kind: domain.KindExpense}, {ID: "work", Name: "Work", Kind: domain.KindIncome}},
		Budgets:    []domain.Budget{{ID: "b", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(30_000)}},
		Goals:      []domain.Goal{{ID: "g", Name: "Trip", TargetAmount: usd(300_000), CurrentAmount: usd(100_000)}},
		Tasks:      []domain.Task{{ID: "t", Title: "Call"}},
		Recurring:  []domain.Recurring{{ID: "r", Label: "Rent", Amount: usd(-90_000), Cadence: domain.CadenceMonthly, NextDue: on(time.December, 29)}},
		Plans:      []domain.Plan{{ID: "p", Name: "Move"}},
		Pools:      []engineenv.PoolDef{{Name: "Safe", AccountIDs: []string{"cash", "euro"}}},
		Groups:     []engineenv.AccountGroupDef{{Name: "Ours", AccountIDs: []string{"cash", "card"}}},
		Events:     []engineenv.EventDef{{Name: "Summer", TxnIDs: []string{"trip"}}},
		CustomDefs: []customfields.Def{{ID: "f", EntityType: "transaction", Key: "tip", Label: "Tip", Type: customfields.TypeNumber}},
		Alloc:      engineenv.AllocData{AmountMinor: 30_000, ReserveMinor: 10_000},
		Planning:   engineenv.PlanningData{RunwayDays: 60, ForecastMonths: 12},
	}, Links: []domain.TxnLink{{ID: "l", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"food", "back"}}}}
}

func read(t *testing.T, r Records, w Window) *Household {
	t.Helper()
	h, err := Of(r, w)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// is checks figures by their exact values.
func is(t *testing.T, h *Household, want map[string]string) {
	t.Helper()
	for name, value := range want {
		v, err := h.Value(name)
		if err != nil || v.String() != value {
			t.Errorf("%s = %v, %v, want %s", name, v, err, value)
		}
	}
}

func TestRead(t *testing.T) {
	r := records()
	r.Data.Transactions[5].Date = on(time.November, 1) // so that all of the month before December is on record
	r.Own = []Definition{{"kept", "income - expense - 100"}, {"daily_allowance", "42"}}
	h := read(t, r, MonthOf(on(time.December, 22)))
	is(t, h, map[string]string{
		// A refund makes the purchase smaller and is no income. Nothing after today counts.
		"income": "3000", "expense": "7251/100", "income_count": "1", "expense_count": "2",
		"report_prev_spend": "50", "report_prev_income": "0", "report_spend_delta_pct": "2251/50",
		"assets": "400249/100", "liabilities": "300", "net_worth": "370249/100",
		"kept":              "282749/100",
		"budget_food_limit": "300", "budget_food_spent": "7251/100", "budget_food_remaining": "22749/100", "budget_food_over": "0",
		"budget_food_percent": "2417/100", "remaining_discretionary": "22749/100", "days_left": "10", "daily_allowance": "42",
		"goal_trip_percent": "100/3", "goal_trip_done": "0",
		"debt_visa_apr": "1999/100", "debt_visa_carry": "1999/400", "interest_drag_monthly": "1999/400",
		"debt_visa_utilization": "100/3", "credit_utilization": "33",
		"account_euro_balance": "225/2", "pool_safe_value": "400249/100", "event_summer_spend": "25/2",
		"alloc_reserved_pct": "100/3", "alloc_allocatable": "200", "runway_days": "60", "cf_txn_tip": "0",
		"recurring_rent_monthly": "-900",
	})
	if about := h.BuiltIn["budget_food_remaining"]; about.Meaning != "budget.remaining" || about.Of != "Food" || about.Subject != OfBudgets || about.Unit != Amount {
		t.Errorf("a figure is described as %+v", about)
	}
	if left, err := h.Value("goal_trip_percent"); err != nil {
		t.Error(err)
	} else if n, err := left.Hundredths(); n != 3333 || err != nil {
		t.Errorf("a third is shown as %d, %v", n, err)
	}
}

// TestRead_Everything checks that every name formulas have ever known is described, and that every
// figure described has a value or says that it has none. Before, the check of a workflow's
// condition knew names that a run could not work out (#634).
func TestRead_Everything(t *testing.T) {
	r := records()
	h := read(t, r, MonthOf(on(time.December, 22)))
	d := r.Data
	d.Now = on(time.December, 22)
	known := slices.Concat(engineenv.Names, slices.Collect(maps.Keys(engineenv.Vars(d))))
	for _, name := range known {
		if _, ok := h.BuiltIn[name]; !ok {
			t.Errorf("%s is not described", name)
		}
	}
	for name, about := range h.BuiltIn {
		unit, err := h.Unit(name)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if unit != about.Unit && !(unit == Typed && about.Unit == Number) {
			t.Errorf("%s counts %d, it is described as %d", name, unit, about.Unit)
		}
		if _, err := h.Value(name); err != nil && ProblemOf(err).Reason != NoValue {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestRead_NoRate checks that an amount without an exchange rate is left out and named, in every
// figure it has a part in and in no other.
func TestRead_NoRate(t *testing.T) {
	r := records()
	r.Data.Rates.Rates = nil
	r.Data.Budgets = append(r.Data.Budgets, domain.Budget{ID: "x", Name: "Abroad", CategoryID: "none", Period: domain.PeriodMonthly, Limit: money.New(9_000, "JPY")})
	h := read(t, r, MonthOf(on(time.December, 22)))
	is(t, h, map[string]string{
		"assets": "388999/100", "net_worth": "358999/100", "account_euro_balance": "0", "expense": "6001/100",
		"liabilities": "300", "account_checking_balance": "388999/100", "accounts": "3", "transactions": "6",
		"budget_abroad_limit": "0",
	})
	for name, want := range map[string][]string{
		"assets": {"EUR"}, "net_worth": {"EUR"}, "account_euro_balance": {"EUR"}, "expense": {"EUR"}, "pool_safe_value": {"EUR"},
		"liabilities": nil, "account_checking_balance": nil, "accounts": nil, "income": nil, "budget_abroad_limit": {"JPY"},
		"group_ours_total": nil, "remaining_discretionary": {"EUR", "JPY"}, "budget_food_spent": {"EUR"},
	} {
		v, err := h.Value(name)
		if err != nil || !slices.Equal(v.Missing, want) {
			t.Errorf("%s misses %v, %v, want %v", name, v.Missing, err, want)
		}
	}
	if r.Data.Accounts[1].OpeningBalance.Amount != 10_000 {
		t.Error("the records were changed")
	}
}

// TestRead_NoRateForNumbers checks amounts that a record keeps as a number of minor units, in the currency of the record: the
// earlier limits of a budget, what was added to one period, and what somebody said that an account held. They used to be
// read as cents of the main currency.
func TestRead_NoRateForNumbers(t *testing.T) {
	december := on(time.December, 1).Format(time.DateOnly)
	r := records()
	r.Data.Rates.Rates = nil
	r.Data.Accounts[1].SaidBalances = []domain.SaidBalance{{Day: on(time.December, 10), Minor: 45_000}}
	r.Data.Budgets = append(r.Data.Budgets,
		domain.Budget{ID: "x", Name: "Abroad", CategoryID: "none", Period: domain.PeriodMonthly, Limit: money.New(9_000, "JPY"), LimitHistory: map[string]int64{december: 9_000}},
		domain.Budget{ID: "y", Name: "Added", CategoryID: "other", Period: domain.PeriodMonthly, Limit: money.New(0, "KWD"), PeriodBoosts: map[string]int64{december: 7_000}, PeriodTopups: map[string]int64{december: 7_000}})
	h := read(t, r, MonthOf(on(time.December, 22)))
	is(t, h, map[string]string{"budget_abroad_limit": "0", "budget_added_limit": "0", "remaining_discretionary": "23999/100", "account_euro_balance": "0", "assets": "388999/100"})
	for name, want := range map[string][]string{"budget_abroad_limit": {"JPY"}, "budget_added_limit": {"KWD"}, "remaining_discretionary": {"EUR", "JPY", "KWD"}, "account_euro_balance": {"EUR"}} {
		if v, err := h.Value(name); err != nil || !slices.Equal(v.Missing, want) {
			t.Errorf("%s misses %v, %v, want %v", name, v.Missing, err, want)
		}
	}
	if r.Data.Budgets[1].LimitHistory[december] != 9_000 {
		t.Error("the records were changed")
	}
}

// TestRead_BudgetAbroad checks a budget in another currency. Its limit used to be taken for an amount
// in the main one: 9000 yen were 90 dollars.
func TestRead_BudgetAbroad(t *testing.T) {
	r := records()
	r.Data.Rates.Rates["JPY"] = currency.Quote(0.01)
	r.Data.Categories = append(r.Data.Categories, domain.Category{ID: "snacks", Name: "Snacks", ParentID: "fun", Kind: domain.KindExpense}, domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense})
	r.Data.Budgets = append(r.Data.Budgets,
		domain.Budget{ID: "x", Name: "Abroad", CategoryID: "fun", Period: domain.PeriodMonthly, Limit: money.New(9_000, "JPY")},
		domain.Budget{ID: "y", Name: "Watched", CategoryID: "fun", Period: domain.PeriodMonthly, TrackingOnly: true, Limit: usd(5_000)})
	r.Data.Transactions = append(r.Data.Transactions, entry("s", "cash", "snacks", on(time.December, 8), usd(-1_000)))
	is(t, read(t, r, MonthOf(on(time.December, 22))), map[string]string{
		"budget_abroad_limit": "90", "budget_abroad_spent": "10", "budget_abroad_remaining": "80", "remaining_discretionary": "30749/100",
	})
}

// TestRead_OneMember checks the figures of some accounts, with a refund that came to another one.
func TestRead_OneMember(t *testing.T) {
	r := records()
	r.Data.Rates.Base = ""
	r.Data.Transactions[2].AccountID = "euro"
	r.Data.Transactions[2].Amount = usd(4_000)
	r.All = r.Data.Transactions
	r.Data.Accounts = r.Data.Accounts[:1]
	r.Data.Transactions = slices.DeleteFunc(slices.Clone(r.All), func(t domain.Transaction) bool { return t.AccountID != "cash" })
	h := read(t, r, MonthOf(on(time.December, 22)))
	is(t, h, map[string]string{"expense": "6001/100", "income": "3000", "accounts": "1", "interest_drag_monthly": "0"})
	r.Data.Rates.Rates = currency.Quotes(map[string]float64{})
	r.Data.Transactions = append(r.Data.Transactions, entry("odd", "cash", "food", on(time.December, 7), money.New(5, "JPY")))
	r.All = append(slices.Clone(r.All), r.Data.Transactions[len(r.Data.Transactions)-1])
	if h, err := Of(r, MonthOf(on(time.December, 22))); err != nil {
		t.Error(err)
	} else if v, err := h.Value("income"); err != nil || !slices.Equal(v.Missing, []string{"JPY"}) {
		t.Errorf("income misses %v, %v", v.Missing, err)
	}
}

// TestOfMember checks that sums are those of a member and what is shared, and that a figure which
// names a record stays about that record. Two accounts with the same name are told apart by a number
// at the end, and that number may not change with who looks.
func TestOfMember(t *testing.T) {
	r := records()
	r.Data.Accounts[0].OwnerID, r.Data.Accounts[2].OwnerID = "bob", "bob"
	r.Data.Accounts[1].Scope = domain.ScopeShared
	r.Data.Accounts = append(r.Data.Accounts,
		domain.Account{ID: "hers", Name: "Checking", OwnerID: "ann", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(700)},
		domain.Account{ID: "loan", Name: "Visa", OwnerID: "ann", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: usd(-12_000), InterestRateAPR: new(10.0)})
	r.Data.Budgets[0].OwnerID, r.Data.Goals[0].OwnerID, r.Data.Tasks[0].MemberID = "bob", "bob", "bob"
	r.Own = []Definition{{"both", "account_checking_balance + account_checking_2_balance"}}
	h, err := OfMember(r, MonthOf(on(time.December, 22)), "ann")
	if err != nil {
		t.Fatal(err)
	}
	is(t, h, map[string]string{
		"accounts": "3", "assets": "239/2", "liabilities": "120", "income": "0", "expense": "0", "budgets": "0", "goals": "0", "tasks": "0",
		"account_checking_balance": "388999/100", "account_checking_2_balance": "7", "both": "389699/100",
		"interest_drag_monthly": "1", "debt_visa_2_carry": "1", "budget_food_limit": "300", "goal_trip_saved": "1000",
	})
	for _, late := range []string{"bob", "ann"} {
		r.Data.Accounts[3].OwnerID = late
		r.Data.Transactions = []domain.Transaction{
			entry("a", "hers", "food", on(time.December, 1), usd(-math.MaxInt64)), entry("b", "hers", "food", on(time.December, 1), usd(-math.MaxInt64)),
		}
		if _, err := OfMember(r, MonthOf(on(time.December, 22)), "ann"); err == nil {
			t.Error("the total fits")
		}
	}
}

// TestVars checks the numbers conditions compare: those of the figures where there are any, those of
// the engine for a definition that adds an amount to a count, and none for a part of the money.
func TestVars(t *testing.T) {
	r := records()
	r.Data.Rates.Rates = nil
	r.Own = []Definition{{"odd", "income + income_count"}}
	h := read(t, r, MonthOf(on(time.December, 22)))
	h.Without("goals", Number)
	got := h.Vars(map[string]float64{"goals": 9, "income": 1, "expense": 2, "odd": 3, "unheard": 4, "days_left": 5})
	if want := map[string]float64{"income": 3000, "odd": 3, "unheard": 4, "days_left": 10, "month": 2026*12 + 11}; !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// TestRead_TooLarge checks that an amount which a figure cannot hold exactly is no figure.
func TestRead_TooLarge(t *testing.T) {
	r := records()
	r.Data.Transactions = nil
	r.Data.Accounts[0].OpeningBalance = usd(1<<51 + 1)
	h := read(t, r, MonthOf(on(time.December, 22)))
	if v, err := h.Value("account_checking_balance"); err == nil {
		t.Errorf("the balance is %v", v)
	}
	r.Data.Transactions = []domain.Transaction{
		entry("a", "cash", "food", on(time.December, 1), usd(-math.MaxInt64)), entry("b", "cash", "food", on(time.December, 1), usd(-math.MaxInt64)),
	}
	if _, err := Of(r, MonthOf(on(time.December, 22))); err == nil {
		t.Error("the total fits")
	}
	if _, err := Of(r, MonthOf(on(time.November, 22))); err != nil {
		t.Errorf("another month: %v", err)
	}
	r.Data.Transactions[0].Date, r.Data.Transactions[1].Date = on(time.November, 29), on(time.November, 29)
	if _, err := Of(r, MonthOf(on(time.December, 22))); err == nil {
		t.Error("the total of the time before fits")
	}
	h = &Household{Decimals: 2}
	if _, ok := h.value(About{Name: "x"}, reading{values: map[string]float64{"x": math.NaN()}}); ok {
		t.Error("not a number is a value")
	}
}

// TestThisMonth checks that the month is the one figures are about, not always the present one.
func TestThisMonth(t *testing.T) {
	r := records()
	for w, want := range map[Window]time.Time{
		MonthOf(on(time.December, 22)): on(time.December, 1),
		{Today: on(time.November, 30), From: on(time.November, 1), To: on(time.November, 30)}: on(time.November, 1),
	} {
		v, err := read(t, r, w).Value(ThisMonth)
		if err != nil || v.Unit != Month || !v.FirstDay(time.UTC).Equal(want) {
			t.Errorf("got %v, %v, want %v", v, err, want)
		}
	}
	if about := Described(r.Data)[ThisMonth]; about.Unit != Month || about.Subject != OfOthers {
		t.Errorf("it is described as %+v", about)
	}
}

// TestAverageMonth checks that the figures about an average month rest on finished ones, and that there
// are none before one is over.
func TestAverageMonth(t *testing.T) {
	r := records()
	w := Window{Today: on(time.December, 20), From: on(time.December, 1), To: on(time.December, 31)}
	for _, name := range []string{"typical_income", "typical_spending", "typical_cost"} {
		// The first record is from late November, so no month is known from its first day.
		if v, err := read(t, r, w).Value(name); ProblemOf(err) == nil || ProblemOf(err).Reason != NoValue {
			t.Errorf("%s = %v, %v without a finished month", name, v, err)
		}
	}
	r.Data.Transactions = append(r.Data.Transactions, entry("oct", "cash", "work", on(time.October, 1), usd(100_000)), entry("nov", "cash", "food", on(time.November, 4), usd(-15_000)),
		domain.Transaction{ID: "repay", AccountID: "cash", TransferAccountID: "loan", Date: on(time.November, 9), Amount: usd(-8_000)},
		domain.Transaction{ID: "repay2", AccountID: "loan", TransferAccountID: "cash", Date: on(time.November, 9), Amount: usd(8_000)})
	r.Data.Accounts = append(r.Data.Accounts, domain.Account{ID: "loan", Name: "Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: usd(-500_000)})
	is(t, read(t, r, w), map[string]string{"typical_income": "500", "typical_spending": "100", "typical_cost": "140"})
}

// TestRead_BudgetWithABillPaidByTransfer checks that a car loan paid by transfer, which is in no category,
// counts in the figures of its budget as it does on the Budgets page.
func TestRead_BudgetWithABillPaidByTransfer(t *testing.T) {
	r := records()
	r.Data.Categories = append(r.Data.Categories, domain.Category{ID: "car", Name: "Car", Kind: domain.KindExpense})
	r.Data.Accounts = append(r.Data.Accounts, domain.Account{ID: "loan", Name: "Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: usd(-900_000)})
	r.Data.Budgets = append(r.Data.Budgets, domain.Budget{ID: "car", Name: "Car", CategoryID: "car", Period: domain.PeriodMonthly, Limit: usd(100_000)})
	r.Data.Recurring = append(r.Data.Recurring, domain.Recurring{ID: "loan", Label: "Car loan", Amount: usd(-90_000), Cadence: domain.CadenceMonthly, NextDue: on(time.December, 15), AccountID: "cash", CategoryID: "car"})
	leg := func(id, account, other string, amount int64) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: account, TransferAccountID: other, Desc: "Car loan", Date: on(time.December, 15), Amount: usd(amount)}
	}
	r.Data.Transactions = append(r.Data.Transactions, entry("gas", "cash", "car", on(time.December, 8), usd(-20_000)),
		leg("out", "cash", "loan", -90_000), leg("in", "loan", "cash", 90_000))
	is(t, read(t, r, MonthOf(on(time.December, 22))), map[string]string{
		"budget_car_limit": "1000", "budget_car_spent": "1100", "budget_car_remaining": "-100", "budget_car_over": "100", "budget_car_percent": "110",
		"remaining_discretionary": "22749/100",
	})
}

// The records begin on 28 November: there is no whole month to call usual, and the days before December are not
// all on record. A name that the household gave its own figure stays its own.
func TestNothingIsSaidAboutAMonthTheRecordsBeganIn(t *testing.T) {
	r := records()
	h := read(t, r, MonthOf(on(time.December, 22)))
	for _, name := range []string{"essential_monthly", "cash_runway_days", "report_burn", "report_runway_months", "assistant_highlights",
		"assistant_spend_pace_delta", "report_income_delta_pct", "report_spend_delta_pct"} {
		if v, err := h.Value(name); err == nil || ProblemOf(err).Reason != NoValue {
			t.Errorf("%s = %v, %v", name, v, err)
		}
	}
	is(t, h, map[string]string{"report_prev_spend": "50", "assistant_spend_prev": "50"})
	r.Own = []Definition{{"report_spend_delta_pct", "7"}}
	is(t, read(t, r, MonthOf(on(time.December, 22))), map[string]string{"report_spend_delta_pct": "7"})
	for i := range r.Data.Transactions {
		r.Data.Transactions[i].Date = r.Data.Transactions[i].Date.AddDate(0, 0, -30)
	}
	whole := r.Data.Transactions[0] // paid on 1 November now
	whole.ID, whole.Date = "one", on(time.October, 1)
	r.Data.Transactions, r.Own = append(r.Data.Transactions, whole), nil
	h = read(t, r, MonthOf(on(time.December, 22)))
	for _, name := range []string{"essential_monthly", "cash_runway_days", "report_burn", "report_runway_months", "assistant_highlights",
		"assistant_spend_pace_delta", "report_income_delta_pct", "report_spend_delta_pct"} {
		if _, err := h.Value(name); err != nil {
			t.Errorf("%s after two whole months: %v", name, err)
		}
	}
}

// Studio keeps only the payments from Window.Since on. Every figure has to be the same as with all of them.
func TestSinceIsFarEnoughForEveryFigure(t *testing.T) {
	r := records()
	for day := on(time.January, 1); day.Before(on(time.December, 20)); day = day.AddDate(0, 0, 1) {
		paid := entry("d"+day.Format("0102"), "cash", "food", day, usd(-int64(day.YearDay())))
		paid.Payee = "Shop " + day.Format("1")
		r.Data.Transactions = append(r.Data.Transactions, paid)
	}
	for _, now := range []time.Time{on(time.December, 22), on(time.May, 31), on(time.March, 1), on(time.February, 28)} {
		r.Data.Now = now
		month := lookback.Month(now)
		for _, w := range []Window{
			{Today: now, From: month.From, To: month.To}, {Today: now, From: now, To: now},
			{Today: now.AddDate(0, 0, -20), From: now.AddDate(0, 0, -30), To: now.AddDate(0, 0, -20)},
		} {
			lines, err := lookback.New(r.Data.Transactions, r.Links, r.Data.Rates, now, lookback.Asked{From: w.Since(now), To: now})
			if err != nil {
				t.Fatal(err)
			}
			some := r
			some.Lines = lines
			all, few := read(t, r, w), read(t, some, w)
			for name := range all.BuiltIn {
				want, wantErr := all.Value(name)
				got, gotErr := few.Value(name)
				if (wantErr == nil) != (gotErr == nil) || got.String() != want.String() {
					t.Errorf("%s of %v seen on %v: %v (%v), want %v (%v)", name, w, now, got, gotErr, want, wantErr)
				}
			}
		}
	}
}

// A window that ended on 28 November is compared with 1 to 28 October, also when somebody looks in December.
func TestThePaceOfAnEarlierMonthIsThatOfTheSameDays(t *testing.T) {
	r := records()
	r.Data.Now = on(time.December, 28)
	r.Data.Transactions = append(r.Data.Transactions, entry("oct2", "cash", "food", on(time.October, 2), usd(-70_000)),
		entry("oct31", "cash", "food", on(time.October, 31), usd(-900)))
	is(t, read(t, r, Window{Today: on(time.November, 28), From: on(time.November, 1), To: on(time.November, 28)}),
		map[string]string{"assistant_spend_pace": "700", "assistant_spend_prev": "709"})
	is(t, read(t, r, MonthOf(on(time.November, 30))), map[string]string{"assistant_spend_pace": "709"})
}
