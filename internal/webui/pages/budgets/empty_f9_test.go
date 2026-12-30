// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// TestEmptyMoreAndZeroBasedPlan pins budgets-1 use F9 (and for-taste 8):
// 1. Without a budget, More offers only How you budget.
// 2. Closing "Plan <next month>" returns to the month the user came from.
// 3. With "Plan everything" (ZeroBased) and no budgets yet, unassigned income and Your plan show from the start.
func TestEmptyMoreAndZeroBasedPlan(t *testing.T) {
	t.Run("without budgets More offers only How you budget", func(t *testing.T) {
		app := webuitest.New(t)
		s := open(t, app, budgets.New(app.Kernel), "/budgets")
		s.WaitFor("empty state", has(s, "Decide where your money goes"))
		s.Press("button", "More")
		s.WaitFor("rules entry", has(s, "How you budget"))
		for _, dead := range []string{"Plan April 2026", "Finish March 2026", "Change all amounts"} {
			if strings.Contains(s.Text(), dead) {
				t.Errorf("empty household More menu offers %q", dead)
			}
		}
	})

	t.Run("closing plan next month returns to month came from", func(t *testing.T) {
		app, api := household(t)
		s := open(t, app, api, "/budgets?month=2026-03")
		s.WaitFor("march", has(s, "March 2026"))
		s.Press("button", "More")
		s.Press("menuitem", "Plan April 2026")
		s.WaitFor("plan april", has(s, "Plan April 2026", "Cancel"))
		if got := s.Router().PeekQuery("month"); got != "2026-04" {
			t.Fatalf("while planning April, month=%q, want 2026-04", got)
		}
		inDrawer(s, "Cancel")
		s.WaitFor("drawer closed", closed(s))
		if got := s.Router().PeekQuery("month"); got != "2026-03" {
			t.Errorf("after closing Plan April 2026, month=%q, want 2026-03", got)
		}
	})

	t.Run("zero-based empty household shows unassigned income and Your plan", func(t *testing.T) {
		app := webuitest.New(t)
		api := budgets.New(app.Kernel)
		if _, err := api.SetMethod(t.Context(), budgets.ZeroBased); err != nil {
			t.Fatal(err)
		}
		if _, err := api.SetIncome(t.Context(), budgets.Income{Kind: budgets.FixedIncome, Fixed: usd(400000)}); err != nil {
			t.Fatal(err)
		}
		s := open(t, app, api, "/budgets")
		s.WaitFor("unassigned income and Your plan", has(s, "You still have $4,000 to plan for", "Your plan", "$4,000.00"))
	})
}
