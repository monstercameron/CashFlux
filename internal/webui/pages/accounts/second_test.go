// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// "Add account" was the second entry of a menu that only shows three dots. It is what a person looks for next to
// updating the balances, so it stands beside that button.
func TestAddAccountStandsBesideUpdateBalances(t *testing.T) {
	app, api := household(t, checking(), savings())
	s := open(t, app, api, "/accounts")
	s.WaitFor("the page", has(s, "Update balances"))
	s.Press("button", "More")
	s.WaitFor("the menu", has(s, "Groups"))
	for _, entry := range s.QueryAll(`[role="menuitem"]`) {
		if entry.Text() == "Add account" {
			t.Error("Add account is in the menu as well")
		}
	}
	s.User.Click(s.QueryAll(`header #add`)[0])
	s.WaitFor("the form", has(s, "How much is in it now?"))

	app.Identity.Become(domain.RoleViewer)
	s = open(t, app, api, "/accounts")
	s.WaitFor("the page", has(s, "Everyday Checking"))
	if has(s, "Add account")() {
		t.Error("a viewer is offered a new account")
	}
}

// With every account put away there is no balance to update, and so no button beside that one.
func TestAHouseholdWithOnlyArchivedAccountsCanAddOne(t *testing.T) {
	app, api := household(t, putAway("old", "Student Savings"))
	s := open(t, app, api, "/accounts")
	s.Press("button", "More")
	s.Press("menuitem", "Add account")
	s.WaitFor("the form", has(s, "How much is in it now?"))
}
