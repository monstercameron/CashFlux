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
		d, err := api.Details(t.Context(), "savings", 30)
		return err == nil && d.Mine
	})
}
