// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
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
