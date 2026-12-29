// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"testing"
)

// A choice of one is no choice: without a named bank and without groups nothing stands above the lists.
func TestNoWayToGroupWithoutTwoOfThem(t *testing.T) {
	app, api := household(t, checking(), sapphire())
	s := open(t, app, api, "/accounts?view=bank")
	s.WaitFor("the lists by kind", has(s, "You own", "Cash and savings", "Cards"))
	if len(s.QueryAll("#view")) > 0 || has(s, "No bank named")() {
		t.Errorf("a household without a named bank can group by bank: %s", s.Text())
	}
}
