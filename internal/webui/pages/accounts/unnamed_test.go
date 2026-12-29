// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// An account whose name is only spaces (from a hand-made backup) says "Account without a name"
// wherever the page shows it, while keeping the stored name untouched.
func TestAnAccountWithOnlySpacesInItsName(t *testing.T) {
	blank := asset("blank", "   ", domain.TypeChecking, 90_00)
	over := asset("over", "\t ", domain.TypeChecking, -25_00)
	app, api := household(t, blank, over, checking())

	s := open(t, app, api, "/accounts")
	s.WaitFor("the unnamed accounts in the list and answer", has(s, "Account without a name", "Account without a name is overdrawn by $25."))

	// Open the drawer of the space-named account: both heading and standing sentence name it.
	s = open(t, app, api, "/accounts?open=blank")
	s.WaitFor("the unnamed drawer", has(s, "Account without a name holds $90."))
	if title := s.QueryAll(`[role="dialog"] h2`); len(title) == 0 || title[0].Text() != "Account without a name" {
		t.Fatalf("drawer title = %q, want Account without a name", func() string {
			if len(title) == 0 {
				return ""
			}
			return title[0].Text()
		}())
	}

	// Update balances, Move money, and Groups also show "Account without a name" rather than blanks.
	s = open(t, app, api, "/accounts?open=update")
	s.WaitFor("update balances", has(s, "Account without a name"))

	s = open(t, app, api, "/accounts?open=transfer")
	s.WaitFor("move money", has(s, "Account without a name ($90)"))

	kerneltest.Seed(t, app.Fixture, kernel.AccountGroups, domain.AccountGroup{ID: "g1", Name: "Daily", AccountIDs: []string{"checking"}})
	s = open(t, app, api, "/accounts?open=groups&sub=g1")
	s.WaitFor("group form", has(s, "Account without a name"))

	// The stored name stays as it was.
	if got := stored(t, app, "blank").Name; got != "   " {
		t.Errorf("stored name changed to %q, want %q", got, "   ")
	}
}
