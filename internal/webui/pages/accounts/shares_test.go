// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import "testing"

// "Ana 60%, Ben 40%" was the last list of the page that it put together by itself.
func TestSharesAreListedAsEverywhere(t *testing.T) {
	split := savings()
	split.OwnershipShares = map[string]int{"ana": 60, "ben": 40}
	app, api := household(t, split)
	s := open(t, app, api, "/accounts?open=savings")
	s.WaitFor("whose it is", has(s, "Ana 60% and Ben 40%"))
}
