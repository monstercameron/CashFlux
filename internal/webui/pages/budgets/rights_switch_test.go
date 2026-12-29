// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// TestRightsFollowThePersonBothWays pins budgets-1 use F5: switching between owner and viewer
// while on /budgets updates the view-only note, More menu, and action buttons at once.
func TestRightsFollowThePersonBothWays(t *testing.T) {
	hasMore := func(s *webuitest.Screen) bool {
		for _, el := range s.QueryAll(`button`) {
			if label, _ := el.Attr("aria-label"); label == "More" {
				return true
			}
		}
		return false
	}
	t.Run("owner to viewer and back", func(t *testing.T) {
		app, api := household(t)
		s := open(t, app, api, "/budgets")
		s.WaitFor("owner view", func() bool {
			return has(s, "Add budget", "Sort them")() && hasMore(s)
		})
		if strings.Contains(s.Text(), "You can look at this page, but not change it.") {
			t.Fatalf("owner sees view-only note: %s", s.Text())
		}

		app.Identity.Become(domain.RoleViewer)
		app.Tell(t.Context(), "household.use")
		s.WaitFor("viewer note appears", has(s, "You can look at this page, but not change it."))
		if hasMore(s) {
			t.Errorf("viewer still sees More menu after switching from owner")
		}
		for _, forbidden := range []string{"Add budget", "Sort them", "Saving accounts", "Decide what gets it", "Make a budget"} {
			if strings.Contains(s.Text(), forbidden) {
				t.Errorf("viewer still sees %q after switching from owner: %s", forbidden, s.Text())
			}
		}

		app.Identity.Become(domain.RoleOwner)
		app.Tell(t.Context(), "household.use")
		s.WaitFor("owner controls return", func() bool {
			return has(s, "Add budget", "Sort them")() && hasMore(s)
		})
		if strings.Contains(s.Text(), "You can look at this page, but not change it.") {
			t.Errorf("view-only note stuck after switching back to owner: %s", s.Text())
		}
	})

	t.Run("viewer mount to owner restores More menu", func(t *testing.T) {
		app, api := household(t)
		app.Identity.Become(domain.RoleViewer)
		s := open(t, app, api, "/budgets")
		s.WaitFor("viewer note", has(s, "You can look at this page, but not change it."))
		if hasMore(s) {
			t.Fatalf("viewer sees More menu")
		}

		app.Identity.Become(domain.RoleOwner)
		app.Tell(t.Context(), "household.use")
		s.WaitFor("owner note gone and More back", func() bool {
			return !strings.Contains(s.Text(), "You can look at this page, but not change it.") &&
				strings.Contains(s.Text(), "Add budget") &&
				hasMore(s)
		})
		s.Press("button", "More")
		s.WaitFor("More menu opens", has(s, "Plan April 2026", "Finish March 2026", "Change all amounts", "How you budget"))
	})

	t.Run("open budget drawer updates rights live", func(t *testing.T) {
		app, api := household(t)
		s := open(t, app, api, "/budgets?open=food")
		s.WaitFor("owner budget drawer", has(s, "Edit", "Move money"))

		app.Identity.Become(domain.RoleViewer)
		app.Tell(t.Context(), "household.use")
		s.WaitFor("drawer drops edit actions", func() bool {
			return !strings.Contains(s.Text(), "Edit") && !strings.Contains(s.Text(), "Move money")
		})

		app.Identity.Become(domain.RoleOwner)
		app.Tell(t.Context(), "household.use")
		s.WaitFor("drawer restores edit actions", has(s, "Edit", "Move money"))
	})
}
