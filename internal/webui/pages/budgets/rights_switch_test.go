// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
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

	t.Run("empty household hides Add budget on viewer switch", func(t *testing.T) {
		app := webuitest.New(t)
		api := budgets.New(app.Fixture.Kernel)
		s := open(t, app, api, "/budgets")
		s.WaitFor("empty owner view", has(s, "Decide where your money goes", "Add budget"))

		app.Identity.Become(domain.RoleViewer)
		app.Tell(t.Context(), "household.use")
		s.WaitFor("viewer note appears", has(s, "You can look at this page, but not change it.", "There are no budgets yet."))
		if strings.Contains(s.Text(), "Add budget") {
			t.Errorf("viewer still sees Add budget on empty household: %s", s.Text())
		}

		app.Identity.Become(domain.RoleOwner)
		app.Tell(t.Context(), "household.use")
		s.WaitFor("owner Add budget returns", has(s, "Add budget"))
	})

	t.Run("open budget drawer updates rights live", func(t *testing.T) {
		app, api := household(t)
		s := open(t, app, api, "/budgets?open=food")
		s.WaitFor("owner budget drawer", has(s, "Edit", "Move money here"))

		app.Identity.Become(domain.RoleViewer)
		app.Tell(t.Context(), "household.use")
		s.WaitFor("drawer drops edit actions", func() bool {
			return !strings.Contains(s.Text(), "Edit") && !strings.Contains(s.Text(), "Move money here")
		})

		app.Identity.Become(domain.RoleOwner)
		app.Tell(t.Context(), "household.use")
		s.WaitFor("drawer restores edit actions", has(s, "Edit", "Move money here"))
	})

	t.Run("dirty edit drawer stays open on viewer switch and refuses save", func(t *testing.T) {
		app, api := household(t)
		s := open(t, app, api, "/budgets?edit=food")
		s.WaitFor("edit form", func() bool { return s.Field("Amount").Value() == "600.00" })
		enter(s, "Amount", "888")

		app.Identity.Become(domain.RoleViewer)
		app.Tell(t.Context(), "household.use")
		s.WaitFor("view-only notice in drawer", has(s, "records, but not change them"))
		if got := s.Field("Amount").Value(); got != "888" {
			t.Fatalf("typed Amount = %q, want 888 preserved", got)
		}
		if dialogs := len(s.QueryAll(`[role="dialog"]`)); dialogs != 1 {
			t.Fatalf("dialogs = %d, want 1 (dirty form stays open)", dialogs)
		}
		inDrawer(s, "Save changes")
		s.WaitFor("save refused in same words", func() bool {
			return strings.Count(s.Text(), "You can look at this household's records, but not change them.") >= 2
		})
		// Switching back to owner keeps the typed value and removes the view-only status banner.
		app.Identity.Become(domain.RoleOwner)
		app.Tell(t.Context(), "household.use")
		s.WaitFor("status banner clears on owner restore", func() bool {
			for _, el := range s.QueryAll(`[role="dialog"] [role="status"]`) {
				if strings.Contains(el.Text(), "records, but not change them") {
					return false
				}
			}
			return true
		})
		if got := s.Field("Amount").Value(); got != "888" {
			t.Fatalf("after switching back to owner, Amount = %q, want 888 preserved", got)
		}
		// Once clean, Close removes ?edit= from the address (dirty Close prompts via GuardDirty).
		enter(s, "Amount", "600.00")
		s.Press("button", "Close")
		s.WaitFor("edit removed from address", func() bool { return s.Router().PeekQuery("edit") == "" })
	})

	t.Run("clean edit drawer closes and clears address on viewer switch", func(t *testing.T) {
		app, api := household(t)
		s := open(t, app, api, "/budgets?edit=food")
		s.WaitFor("edit form", func() bool { return s.Field("Amount").Value() == "600.00" })

		app.Identity.Become(domain.RoleViewer)
		app.Tell(t.Context(), "household.use")
		s.WaitFor("edit cleared from address", func() bool {
			return s.Router().PeekQuery("edit") == "" && len(s.QueryAll(`[role="dialog"]`)) == 0
		})
		app.Identity.Become(domain.RoleOwner)
		app.Tell(t.Context(), "household.use")
		s.Flush()
		if got := s.Router().PeekQuery("edit"); got != "" {
			t.Errorf("switching back to owner kept edit=%q", got)
		}
		if dialogs := len(s.QueryAll(`[role="dialog"]`)); dialogs != 0 {
			t.Errorf("switching back to owner reopened dialog (count=%d)", dialogs)
		}
	})
}
