// SPDX-License-Identifier: MIT

package budgetview

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBuildOverageBreakdownReconcilesNetMonthlyOverage(t *testing.T) {
	// Synthetic example from #119:
	// $180 over in Dining ($380 spent vs $200 plan),
	// $70 under in Groceries ($230 spent vs $300 plan),
	// $40 unbudgeted ($25 Travel + $15 Uncategorized)
	// => $150 net overage ($650 total spent - $500 plan).
	statuses := []budgeting.Status{
		{
			Budget: domain.Budget{ID: "b-dining", Name: "Dining", CategoryID: "c-dining"},
			Limit:  money.New(20000, "USD"),
			Spent:  money.New(38000, "USD"),
		},
		{
			Budget: domain.Budget{ID: "b-groc", Name: "Groceries", CategoryID: "c-groc"},
			Limit:  money.New(30000, "USD"),
			Spent:  money.New(23000, "USD"),
		},
	}
	unbudgeted := budgeting.Unbudgeted{
		Categories: []budgeting.UnbudgetedCategory{
			{CategoryID: "c-travel", Name: "Travel", Amount: money.New(2500, "USD")},
			{CategoryID: "", Name: "", Amount: money.New(1500, "USD")},
		},
		Total: money.New(4000, "USD"),
	}
	catNames := map[string]string{
		"c-dining": "Dining",
		"c-groc":   "Groceries",
		"c-travel": "Travel",
	}
	got := BuildOverageBreakdown(statuses, unbudgeted, catNames, "USD")
	if got.TotalPlanMinor != 50000 || got.TotalSpentMinor != 65000 || got.NetOverageMinor != 15000 {
		t.Fatalf("totals = plan:%d spent:%d net:%d, want 50000/65000/15000", got.TotalPlanMinor, got.TotalSpentMinor, got.NetOverageMinor)
	}
	if len(got.OverItems) != 1 || got.OverItems[0].Label != "Dining" || got.OverItems[0].DeltaMinor != 18000 {
		t.Fatalf("OverItems = %+v, want Dining +18000", got.OverItems)
	}
	if len(got.UnderItems) != 1 || got.UnderItems[0].Label != "Groceries" || got.UnderItems[0].DeltaMinor != 7000 {
		t.Fatalf("UnderItems = %+v, want Groceries -7000", got.UnderItems)
	}
	if len(got.UnbudgetedItems) != 2 || got.UnbudgetedItems[0].Label != "Travel" || got.UnbudgetedItems[1].Kind != "uncategorized" {
		t.Fatalf("UnbudgetedItems = %+v, want Travel (2500) then Uncategorized (1500)", got.UnbudgetedItems)
	}
}

func TestBuildMonthlyOverageBreakdownReconcilesMixedCadencesAndOverlap167(t *testing.T) {
	novStart := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	decStart := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	rates := currency.Rates{Base: "USD"}

	cats := []domain.Category{
		{ID: "c-food", Name: "Food"},
		{ID: "c-groc", Name: "Groceries", ParentID: "c-food"},
		{ID: "c-travel", Name: "Travel"},
		{ID: "c-annual", Name: "Splurges"},
		{ID: "c-coffee", Name: "Coffee"},
	}
	bGroc := domain.Budget{ID: "b-groc", Name: "Groceries", CategoryID: "c-groc", Period: domain.PeriodMonthly, Limit: money.New(30000, "USD")}
	bFood := domain.Budget{ID: "b-food", Name: "Food", CategoryID: "c-food", Period: domain.PeriodMonthly, Limit: money.New(10000, "USD")}
	bTravel := domain.Budget{ID: "b-travel", Name: "Travel", CategoryID: "c-travel", Period: domain.PeriodQuarterly, Limit: money.New(60000, "USD")} // $200/mo
	bAnnual := domain.Budget{ID: "b-annual", Name: "Splurges", CategoryID: "c-annual", Period: domain.PeriodYearly, Limit: money.New(600000, "USD")} // $500/mo
	bWeekly := domain.Budget{ID: "b-coffee", Name: "Coffee", CategoryID: "c-coffee", Period: domain.PeriodWeekly, Limit: money.New(2500, "USD")} // $108.33/mo

	statuses := []budgeting.Status{
		{Budget: bGroc, Base: bGroc.Limit, Limit: bGroc.Limit, Spent: money.New(40000, "USD")},
		{Budget: bFood, Base: bFood.Limit, Limit: bFood.Limit, Spent: money.New(40000, "USD")},
		{Budget: bTravel, Base: bTravel.Limit, Limit: bTravel.Limit, Spent: money.New(50000, "USD")}, // quarter spend, not Nov spend
		{Budget: bAnnual, Base: bAnnual.Limit, Limit: bAnnual.Limit, Spent: money.New(500000, "USD")}, // year spend, not Nov spend
		{Budget: bWeekly, Base: bWeekly.Limit, Limit: bWeekly.Limit, Spent: money.New(1000, "USD")},
	}
	txns := []domain.Transaction{
		// In November, overlaps bGroc + bFood (parent category) — must count ONCE ($400).
		{ID: "t1", Date: time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC), CategoryID: "c-groc", Amount: money.New(-40000, "USD")},
		// In October (same Q4/year) — must NOT count in November monthly breakdown.
		{ID: "t2", Date: time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC), CategoryID: "c-travel", Amount: money.New(-50000, "USD")},
		// In November, Travel ($150) + Uncategorized ($71.97).
		{ID: "t3", Date: time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC), CategoryID: "c-travel", Amount: money.New(-15000, "USD")},
		{ID: "t4", Date: time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC), CategoryID: "", Amount: money.New(-7197, "USD")},
	}
	ledger := budgeting.NewNettedLedger(txns)

	// Compare against PrepareSummarySpending (headline total) and NormalizeBudgets (headline plan).
	headlineSpend := PrepareSummarySpending(SummarySpendingInput{
		Ledger: ledger, Categories: cats, Statuses: statuses,
		Start: novStart, End: decStart, Now: now, Rates: rates, Base: "USD",
	})
	norm, err := budgeting.NormalizeBudgets([]domain.Budget{bGroc, bFood, bTravel, bAnnual, bWeekly}, domain.PeriodMonthly, rates)
	if err != nil {
		t.Fatalf("NormalizeBudgets: %v", err)
	}

	got := BuildMonthlyOverageBreakdown(MonthlyOverageInput{
		Ledger: ledger, Categories: cats, Statuses: statuses,
		Start: novStart, End: decStart, Now: now, Rates: rates, Base: "USD",
		CatNames: map[string]string{"c-groc": "Groceries", "c-food": "Food", "c-travel": "Travel"},
	})

	wantSpend := headlineSpend.TotalAmount().Amount // 40000 + 15000 + 7197 = 62197
	wantPlan := norm.Total.Amount                   // 30000 + 10000 + 20000 + 50000 + 10833 = 120833
	if got.TotalSpentMinor != wantSpend {
		t.Fatalf("TotalSpentMinor = %d, want headline spend %d", got.TotalSpentMinor, wantSpend)
	}
	if got.TotalPlanMinor != wantPlan {
		t.Fatalf("TotalPlanMinor = %d, want headline plan %d", got.TotalPlanMinor, wantPlan)
	}
	if got.NetOverageMinor != wantSpend-wantPlan {
		t.Fatalf("NetOverageMinor = %d, want %d", got.NetOverageMinor, wantSpend-wantPlan)
	}
	// Verify signed contributions reconcile exactly to NetOverageMinor.
	var signedSum int64
	for _, it := range got.OverItems {
		signedSum += it.DeltaMinor
	}
	for _, it := range got.UnbudgetedItems {
		signedSum += it.DeltaMinor
	}
	for _, it := range got.UnderItems {
		signedSum -= it.DeltaMinor
	}
	if signedSum != got.NetOverageMinor {
		t.Fatalf("signed contribution sum = %d, want NetOverageMinor %d", signedSum, got.NetOverageMinor)
	}
}
