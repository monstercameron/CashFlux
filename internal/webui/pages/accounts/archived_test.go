// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// putAway is an account that was archived.
func putAway(id, name string) domain.Account {
	out := asset(id, name, domain.TypeSavings, 75_00)
	out.Archived = true
	return out
}

func TestTheSearchFindsAnArchivedAccount(t *testing.T) {
	app, api := household(t, checking(), savings(), putAway("old", "Student Savings"))
	s := open(t, app, api, "/accounts?q=student")
	s.WaitFor("the archived account", has(s, "Archived", "Student Savings"))
	if !lacks(s, "No account is called")() {
		t.Error("the page says that there is no such account above the account")
	}
	s = open(t, app, api, "/accounts?q=rainy&archived=1")
	s.WaitFor("the account in use", has(s, "Rainy Day Savings"))
	if !lacks(s, "Student Savings")() {
		t.Error("an archived account of another name is listed too")
	}
	s = open(t, app, api, "/accounts?q=nowhere&archived=1")
	s.WaitFor("no match", has(s, "No account is called “nowhere”"))
}

// entries are what the menu of the page offers.
func entries(s *webuitest.Screen) string {
	s.Press("button", "More")
	s.WaitFor("the menu", func() bool { return len(s.QueryAll(`[role^="menuitem"]`)) > 0 })
	var out []string
	for _, entry := range s.QueryAll(`[role^="menuitem"]`) {
		out = append(out, entry.Text())
	}
	return strings.Join(out, ", ")
}

func TestArchivedAccountsAreOfferedWhenThereAreAny(t *testing.T) {
	app, api := household(t, checking(), savings())
	s := open(t, app, api, "/accounts")
	s.WaitFor("the answer", has(s, "in cash and savings"))
	if got := entries(s); strings.Contains(got, "archived") {
		t.Errorf("nothing is archived, and the menu has %s", got)
	}
	app, api = household(t, checking(), putAway("old", "Student Savings"))
	s = open(t, app, api, "/accounts")
	s.WaitFor("the answer", has(s, "in cash and savings"))
	if got := entries(s); !strings.Contains(got, "Show archived accounts") {
		t.Fatalf("one account is archived, and the menu has %s", got)
	}
	s.Press("menuitemcheckbox", "Show archived accounts")
	s.WaitFor("the archived account", has(s, "Student Savings"))
}

func TestAHouseholdWithOnlyArchivedAccounts(t *testing.T) {
	app, api := household(t, putAway("old", "Student Savings"))
	s := open(t, app, api, "/accounts")
	s.WaitFor("what there is", has(s, "All accounts are archived"))
	s.Press("button", "Show archived accounts")
	s.WaitFor("the archived account", has(s, "Student Savings"))
}
