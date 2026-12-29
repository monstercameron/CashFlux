// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Somebody who can only look had no menu, and with it no way to choose the account their own transactions start with.
func TestAViewerChoosesTheirOwnDefault(t *testing.T) {
	app, api := household(t, checking(), savings())
	kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "member-viewer", Name: "Kim", Role: domain.RoleViewer})
	app.Identity.Become(domain.RoleViewer)
	s := open(t, app, api, "/accounts?open=savings")
	inDrawer(s, "More")
	s.WaitFor("the menu", has(s, "Use for my new transactions"))
	for _, more := range []string{"Edit details", "Use for everyone’s new transactions", "Archive", "Delete account"} {
		if has(s, more)() {
			t.Errorf("a viewer is offered %q", more)
		}
	}
	s.Press("menuitemcheckbox", "Use for my new transactions")
	s.WaitFor("the choice", func() bool {
		d, err := api.Details(t.Context(), "savings", 1)
		return err == nil && d.Mine
	})
}

// Somebody who can only look read "Move at least …", "Cover this first" and "Put accounts together …", and could do none of it.
func TestAViewerIsAskedForNothing(t *testing.T) {
	overdrawn := asset("bills", "Bills Account", domain.TypeChecking, -120_00)
	app, api := household(t, checking(), savings(), overdrawn)
	kerneltest.Seed(t, app.Fixture, kernel.SweepRules, domain.SweepRule{ID: "rest", SourceAccountID: "checking", DestAccountID: "savings", KeepMinor: 1_000_00, Cadence: domain.SweepMonthly, Enabled: true})
	kerneltest.Seed(t, app.Fixture, kernel.AccountGroups, domain.AccountGroup{ID: "family", Name: "Family", AccountIDs: []string{"savings"}})
	kerneltest.Seed(t, app.Fixture, kernel.Institutions, domain.Institution{ID: "north", Name: "Northern Bank"})
	asks := []string{"Move at least", "takes at least", "Cover this first", "To move now", "until you say so", "Put accounts together", "Keep the website"}
	for address, says := range map[string]string{
		"/accounts":             "Bills Account is overdrawn by $120.",
		"/accounts?open=bills":  "Bills Account is overdrawn by $120.",
		"/accounts?open=spare":  "Bills Account is overdrawn by $120.",
		"/accounts?open=groups": "Family",
		"/accounts?open=banks":  "Northern Bank",
	} {
		app.Identity.Become(domain.RoleViewer)
		s := open(t, app, api, address)
		s.WaitFor(says, has(s, says))
		if address == "/accounts" && strings.Count(s.Text(), "Bills Account is overdrawn by $120.") != 1 {
			t.Errorf("%s repeats the shortage: %s", address, s.Text())
		}
		for _, ask := range asks {
			if has(s, ask)() {
				t.Errorf("%s asks a viewer: %q", address, ask)
			}
		}
	}
	// A second overdrawn account is still reported once in the attention list.
	app2, api2 := household(t, checking(), overdrawn, asset("cash", "Cash Wallet", domain.TypeCash, -40_00))
	app2.Identity.Become(domain.RoleViewer)
	s2 := open(t, app2, api2, "/accounts")
	s2.WaitFor("both shortages", has(s2, "Bills Account is overdrawn by $120.", "Cash Wallet is overdrawn by $40."))
	if strings.Count(s2.Text(), "Bills Account is overdrawn by $120.") != 1 || strings.Count(s2.Text(), "Cash Wallet is overdrawn by $40.") != 1 {
		t.Errorf("two overdrawn accounts repeated a shortage: %s", s2.Text())
	}
}

// Losing edit rights while a non-form drawer (matching a statement) is open redraws the drawer
// right away to say the person can only look.
func TestOpenMatchDrawerSwitchesToViewOnlyWhenEditRightIsRemoved(t *testing.T) {
	app, api := household(t, checking())
	s := open(t, app, api, "/accounts?match=checking")
	s.WaitFor("match step", has(s, "Last day", "Balance on that day"))
	app.Identity.Become(domain.RoleViewer)
	app.Tell(t.Context(), "members.edit")
	s.WaitFor("view-only drawer", has(s, "You can look at this page, but not change it."))
}
