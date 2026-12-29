// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// A person who can only look has no button to add a group or a bank. Without any, the drawer asked them to put accounts
// together and showed nothing else, so nobody could tell whether something was missing.
func TestSomebodyWhoOnlyLooksReadsThatThereAreNone(t *testing.T) {
	for address, want := range map[string]struct{ none, asks string }{
		"?open=groups": {"There are no groups yet.", "Put accounts together"},
		"?open=banks":  {"There are no banks here yet.", "Keep the website"},
	} {
		app, api := household(t, checking())
		s := open(t, app, api, "/accounts"+address)
		s.WaitFor("what the drawer is for", has(s, want.asks))
		if has(s, want.none)() {
			t.Errorf("%s: somebody who can add one reads that there are none beside the button", address)
		}

		app, api = household(t, checking())
		app.Identity.Become(domain.RoleViewer)
		s = open(t, app, api, "/accounts"+address)
		s.WaitFor(want.none, has(s, want.none))
		if has(s, want.asks)() {
			t.Errorf("%s: somebody who can only look is asked to do something", address)
		}
	}
}
