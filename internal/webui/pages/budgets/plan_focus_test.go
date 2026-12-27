// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"testing"
)

// TestPlanNextMonthFocusesFirstField pins R7-specialist-6-7: opening "Plan <next month>" from the
// More menu must move focus onto the first form field once the proposal loads, not leave it on Close.
func TestPlanNextMonthFocusesFirstField(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets?month=2026-03")
	s.WaitFor("budgets page", has(s, "March 2026"))
	s.Press("button", "More")
	s.Press("menuitem", "Plan April 2026")
	s.WaitFor("plan drawer fields", has(s, "Save the plan", "Cancel"))
	s.WaitFor("focus moves to first field", func() bool {
		id := s.FocusedID()
		if id == "" {
			return false
		}
		els := s.QueryAll("[role=dialog] input#" + id)
		return len(els) == 1
	})
}
