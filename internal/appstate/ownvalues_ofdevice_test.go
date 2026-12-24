// SPDX-License-Identifier: MIT

package appstate

import "testing"

func TestOfDevice(t *testing.T) {
	for name, want := range map[string]bool{
		"cashflux:credvault": true, "cashflux:member-pins": true, "cashflux:applock": true, "cashflux:websearch-key": true,
		"cashflux:cred:openai": true, "cashflux:cred:refresh:made-up": true,
		"cashflux:webauthn-credid": true, "cashflux:webauthn-salt": true, "cashflux:webauthn-vault": true,
		"cashflux:theme": false, "cashflux:prefs": false, "cashflux:credit-view": false, "": false,
	} {
		if OfDevice(name) != want {
			t.Errorf("%q: want %v", name, want)
		}
	}
}
