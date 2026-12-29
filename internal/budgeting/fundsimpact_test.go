// SPDX-License-Identifier: MIT

package budgeting

import "testing"

// Every action has to name at least one thing it changes. An empty description
// is how "Release unused funds" ended up meaning nothing in particular.
func TestEveryFundsActionNamesItsScope(t *testing.T) {
	for i, a := range FundsActions {
		if len(a.Scopes) == 0 {
			t.Errorf("action %d has no scope; every action must say what it touches", i)
		}
	}
}

// Deleting a budget IS reversible — Ctrl+Z restores it, verified in a browser.
// The confirmation used to say "This can't be undone", which is the C571 defect:
// a confirmation that overstates the risk teaches people to click through them.
func TestDeleteBudgetIsDescribedAsReversible(t *testing.T) {
	if !ImpactDeleteBudget.Reversible {
		t.Error("ImpactDeleteBudget.Reversible = false, but Ctrl+Z restores a deleted budget")
	}
	if !ImpactDeleteBudget.Destructive {
		t.Error("ImpactDeleteBudget.Destructive = false; removing a budget earns danger styling")
	}
}
