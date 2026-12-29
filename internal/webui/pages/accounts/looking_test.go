// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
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
	asks := []string{"Move at least", "Cover this first", "To move now", "until you say so", "Put accounts together", "Keep the website"}
	for address, says := range map[string]string{
		"/accounts":             "It takes at least $120 to cover Bills Account.",
		"/accounts?open=bills":  "It takes at least $120 to cover Bills Account.",
		"/accounts?open=spare":  "Bills Account is overdrawn by $120.",
		"/accounts?open=groups": "Family",
		"/accounts?open=banks":  "Northern Bank",
	} {
		app.Identity.Become(domain.RoleViewer)
		s := open(t, app, api, address)
		s.WaitFor(says, has(s, says))
		for _, ask := range asks {
			if has(s, ask)() {
				t.Errorf("%s asks a viewer: %q", address, ask)
			}
		}
	}
}
