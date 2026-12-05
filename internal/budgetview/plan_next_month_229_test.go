// SPDX-License-Identifier: MIT

package budgetview

import "testing"

func TestUncoveredActualMinorIncludesUncategorized229(t *testing.T) {
	plan := NextMonthPlan{
		Currency:              "USD",
		UnbudgetedActualMinor: 166017,
		Unbudgeted: []UnbudgetedChoice{
			{CategoryID: "car-ins", Name: "Car insurance", ActualMinor: 46000, Action: "leave"},
			{CategoryID: "hoa", Name: "HOA dues", ActualMinor: 112820, Action: "leave"},
			{CategoryID: "__uncategorized__", Name: "Uncategorized", ActualMinor: 7197, Uncategorized: true, Action: "leave"},
		},
	}
	if got := plan.UncoveredActualMinor(); got != 166017 {
		t.Fatalf("UncoveredActualMinor() = %d, want 166017 (including $71.97 uncategorized)", got)
	}
	// Skipping uncategorized removes it from uncovered without creating a budget row.
	skipped := plan.SetUnbudgetedAction("__uncategorized__", "skip")
	if got := skipped.UncoveredActualMinor(); got != 158820 {
		t.Fatalf("after skip UncoveredActualMinor() = %d, want 158820", got)
	}
	// Attempting "include" on uncategorized stays "leave" and never adds a bogus row.
	inc := plan.SetUnbudgetedAction("__uncategorized__", "include")
	if len(inc.Rows) != 0 {
		t.Fatalf("uncategorized include added %d rows, want 0", len(inc.Rows))
	}
}
