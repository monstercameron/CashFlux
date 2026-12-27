// SPDX-License-Identifier: MIT

package reportview

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBudgetAdherenceConvertsNativeSpendBeforeComparing(t *testing.T) {
	b := domain.Budget{ID: "food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(10000, "EUR")}
	bounds := []time.Time{day(time.January, 1), day(time.February, 1), day(time.March, 1), day(time.April, 1), day(time.May, 1)}
	txns := budgeting.NettedLedger{
		{Date: day(time.February, 2), CategoryID: "food", Amount: money.New(-10000, "EUR")},
		{Date: day(time.March, 2), CategoryID: "food", Amount: money.New(-11000, "EUR")},
		{Date: day(time.April, 2), CategoryID: "food", Amount: money.New(-15000, "EUR")},
		{Date: day(time.May, 1), CategoryID: "food", Amount: money.New(-999999, "EUR")},
	}
	got, err := BuildBudgetAdherence([]domain.Budget{b}, txns, bounds, currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 2})})
	if err != nil {
		t.Fatal(err)
	}
	if got.Counted != 1 || got.Clean != 0 || len(got.Rows) != 1 {
		t.Fatalf("summary = %+v", got)
	}
	row := got.Rows[0]
	if row.Limit != 20000 || row.MonthsOver != 1 || len(row.Months) != 4 {
		t.Fatalf("row = %+v", row)
	}
	for i, state := range []AdherenceState{AdherenceQuiet, AdherenceWithin, AdherenceNear, AdherenceOver} {
		if row.Months[i].State != state {
			t.Fatalf("month %d state = %q, want %q", i, row.Months[i].State, state)
		}
	}
	if row.Months[3].Spent != 30000 {
		t.Fatalf("native amount labelled as base: %+v", row.Months[3])
	}
}

func TestBudgetAdherenceAnnualCapsUseSharedCadenceRules(t *testing.T) {
	bounds := make([]time.Time, 13)
	for i := range bounds {
		bounds[i] = time.Date(2026, time.Month(1+i), 1, 0, 0, 0, 0, time.UTC)
	}
	for _, tc := range []struct {
		period domain.Period
		count  int64
	}{{domain.PeriodWeekly, 52}, {domain.PeriodBiweekly, 26}, {domain.PeriodSemimonthly, 24}, {domain.PeriodQuarterly, 4}, {domain.PeriodYearly, 1}} {
		t.Run(string(tc.period), func(t *testing.T) {
			b := domain.Budget{ID: "b", CategoryID: "food", Period: tc.period, Limit: money.New(10000, "EUR")}
			cap := 20000 * tc.count
			txns := budgeting.NettedLedger{{Date: bounds[0], CategoryID: "food", Amount: money.New(-cap-1, "USD")}}
			got, err := BuildBudgetAdherence([]domain.Budget{b}, txns, bounds, currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 2})})
			if err != nil {
				t.Fatal(err)
			}
			row := got.Rows[0]
			// Native EUR rounds the odd USD cent before display conversion.
			if row.AnnualLimit != cap || row.AnnualSpent != cap+2 || row.AnnualOver != 2 || row.AnnualPercent != 100 || row.AnnualState != AdherenceNear || got.Clean != 0 {
				t.Fatalf("annual = %+v / %+v", row, got)
			}
		})
	}
}

func TestBudgetAdherenceUsesNettedLedgerAndSplitOwners(t *testing.T) {
	bounds := []time.Time{day(time.March, 1), day(time.April, 1), day(time.May, 1)}
	budgets := []domain.Budget{
		{ID: "household", CategoryID: "food", Limit: money.New(5000, "USD")},
		{ID: "mine", CategoryID: "food", Scope: domain.ScopeIndividual, OwnerID: "me", Limit: money.New(2000, "USD")},
	}
	txns := []domain.Transaction{
		{ID: "purchase", Date: day(time.March, 2), CategoryID: "food", Amount: money.New(-8000, "USD")},
		{ID: "refund", Date: day(time.April, 2), CategoryID: "food", Amount: money.New(4000, "USD")},
		{ID: "split", Date: day(time.March, 3), MemberID: "them", Amount: money.New(-5000, "USD"), Splits: []domain.CategorySplit{
			{CategoryID: "food", MemberID: "me", Amount: money.New(-1000, "USD")},
			{CategoryID: "other", MemberID: "them", Amount: money.New(-4000, "USD")},
		}},
		{Date: day(time.March, 3), CategoryID: "food", Amount: money.New(-999999, "USD"), TransferAccountID: "savings"},
		{Date: day(time.March, 3), CategoryID: "food", Amount: money.New(-999999, "USD"), ExcludeFromReports: true},
	}
	links := []domain.TxnLink{{ID: "pair", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"purchase", "refund"}, Amount: money.New(4000, "USD")}}
	got, err := BuildBudgetAdherence(budgets, budgeting.NewNettedLedgerWithLater(txns, links), bounds, currency.Rates{Base: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Clean != 2 || got.Counted != 2 || got.Rows[0].Months[0].Spent != 5000 || got.Rows[0].Months[1].Spent != 0 || got.Rows[1].Months[0].Spent != 1000 {
		t.Fatalf("refund/split attribution = %+v", got)
	}
	if txns[0].Amount.Amount != -8000 || txns[2].Splits[0].Amount.Amount != -1000 {
		t.Fatal("report mutated the source ledger")
	}
}

func TestBudgetAdherenceFailuresNeverCountAsClean(t *testing.T) {
	bounds := []time.Time{day(time.June, 1), day(time.July, 1)}
	budgets := []domain.Budget{
		{ID: "valid", CategoryID: "safe", Limit: money.New(100, "USD")},
		{ID: "missing-limit-rate", Limit: money.New(100, "GBP")},
		{ID: "missing-spend-rate", CategoryID: "bad", Limit: money.New(100, "USD")},
		{ID: "zero", Limit: money.New(0, "USD")},
	}
	txns := budgeting.NettedLedger{{Date: bounds[0], CategoryID: "bad", Amount: money.New(-100, "EUR")}}
	got, err := BuildBudgetAdherence(budgets, txns, bounds, currency.Rates{Base: "USD"})
	if err == nil || got.Counted != 1 || got.Clean != 1 || len(got.Rows) != 1 || got.Rows[0].Budget.ID != "valid" {
		t.Fatalf("failed rows inflated summary: %+v, %v", got, err)
	}
	if got, err := BuildBudgetAdherence(budgets, txns, nil, currency.Rates{Base: "USD"}); err != nil || len(got.Rows) != 0 {
		t.Fatalf("no window = %+v, %v", got, err)
	}
}

// #547: a non-monthly budget in a 3-month or 24-month report must be measured against the limit for
// that report's length of time, never always against a full year.
func TestBudgetAdherenceScalesLimitToReportWindow(t *testing.T) {
	weekly := domain.Budget{ID: "w", Name: "Groceries", CategoryID: "food", Period: domain.PeriodWeekly, Limit: money.New(100_00, "USD")}
	// 3-month report (Jan..Apr): $100/week is $1,300 for 3 months; $2,000 spent is $700 over, not within limit.
	threeMonths := []time.Time{day(time.January, 1), day(time.February, 1), day(time.March, 1), day(time.April, 1)}
	txns3 := budgeting.NettedLedger{{Date: day(time.February, 10), CategoryID: "food", Amount: money.New(-2000_00, "USD")}}
	got3, err := BuildBudgetAdherence([]domain.Budget{weekly}, txns3, threeMonths, currency.Rates{Base: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got3.Rows) != 1 || got3.Rows[0].AnnualLimit != 1300_00 || got3.Rows[0].AnnualOver != 700_00 || got3.Rows[0].AnnualState != AdherenceOver || got3.Clean != 0 {
		t.Errorf("3-month report = %+v (clean=%d), want limit 130000, over 70000, state over, clean 0", got3.Rows, got3.Clean)
	}

	// 24-month report (2025..2026): $100/week is $10,400 for 2 years; $9,000 spent is within limit, not over.
	twentyFour := make([]time.Time, 25)
	for i := range twentyFour {
		twentyFour[i] = time.Date(2025, time.Month(1+i), 1, 0, 0, 0, 0, time.UTC)
	}
	txns24 := budgeting.NettedLedger{
		{Date: time.Date(2025, time.June, 10, 0, 0, 0, 0, time.UTC), CategoryID: "food", Amount: money.New(-4500_00, "USD")},
		{Date: time.Date(2026, time.June, 10, 0, 0, 0, 0, time.UTC), CategoryID: "food", Amount: money.New(-4500_00, "USD")},
	}
	got24, err := BuildBudgetAdherence([]domain.Budget{weekly}, txns24, twentyFour, currency.Rates{Base: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got24.Rows) != 1 || got24.Rows[0].AnnualLimit != 10400_00 || got24.Rows[0].AnnualOver != 0 || got24.Rows[0].AnnualState != AdherenceWithin || got24.Clean != 1 {
		t.Errorf("24-month report = %+v (clean=%d), want limit 1040000, over 0, state within, clean 1", got24.Rows, got24.Clean)
	}
}

// #547: "How far budgets landed from plan" must sum limits over the whole report window, convert
// foreign-currency limits and spend into base currency, label each row by its budget name (so two
// budgets for one category are distinct), and name budgets that could not be worked out.
func TestBuildBudgetVarianceMatchesWindowCurrencyNameAndLeftOut(t *testing.T) {
	from := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	cats := []domain.Category{{ID: "food", Name: "Food"}}
	budgets := []domain.Budget{
		{ID: "groceries", Name: "Groceries", CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(400_00, "USD")},
		{ID: "euro-lunches", Name: "Work lunches", CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(400_00, "EUR")},
		{ID: "tokyo", Name: "Tokyo travel", CategoryID: "travel", Period: domain.PeriodMonthly, Limit: money.New(50000, "JPY")},
	}
	var txns budgeting.NettedLedger
	for m := 1; m <= 12; m++ {
		txns = append(txns, domain.Transaction{
			Date: time.Date(2026, time.Month(m), 15, 0, 0, 0, 0, time.UTC), CategoryID: "food", Amount: money.New(-400_00, "USD"),
		})
	}
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 2})}
	got := BuildBudgetVariance(budgets, txns, cats, from, to, rates, "Uncategorized")
	if len(got.LeftOut) != 1 || got.LeftOut[0] != "Tokyo travel" {
		t.Fatalf("LeftOut = %v, want [Tokyo travel]", got.LeftOut)
	}
	byID := map[string]struct {
		label               string
		limit, spent, delta int64
		onPlan              bool
	}{}
	for _, r := range got.Report.Rows {
		byID[r.BudgetID] = struct {
			label               string
			limit, spent, delta int64
			onPlan              bool
		}{r.Label, r.LimitMinor, r.SpentMinor, r.DeltaMinor, r.OnPlan()}
	}
	g := byID["groceries"]
	if g.label != "Groceries" || g.limit != 4800_00 || g.spent != 4800_00 || g.delta != 0 || !g.onPlan {
		t.Errorf("groceries = %+v, want label Groceries, limit 480000, spent 480000, delta 0, onPlan", g)
	}
	e := byID["euro-lunches"]
	if e.label != "Work lunches" || e.limit != 9600_00 || e.spent != 4800_00 || e.delta != -4800_00 {
		t.Errorf("euro-lunches = %+v, want label Work lunches, limit 960000 ($9,600 for EUR 400*12 at 2x), spent 480000", e)
	}
}

func TestBudgetVarianceUsesMidMonthWeeklyLimit(t *testing.T) {
	from := time.Date(2026, time.October, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)
	weekly := domain.Budget{
		ID: "w", Name: "Weekly", CategoryID: "food", Period: domain.PeriodWeekly,
		Limit: money.New(60000, "USD"), LimitHistory: map[string]int64{"2026-01-01": 50000, "2026-10-19": 60000},
	}
	got := BuildBudgetVariance([]domain.Budget{weekly}, nil, []domain.Category{{ID: "food", Name: "Food"}}, from, to, currency.Rates{Base: "USD"}, "Uncategorized")
	if len(got.Report.Rows) != 1 || got.Report.Rows[0].LimitMinor != 234839 {
		t.Fatalf("weekly October report limit = %+v, want 234839", got.Report.Rows)
	}
}
