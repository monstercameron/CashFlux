// SPDX-License-Identifier: MIT

package budgetview

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/budgeting"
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
