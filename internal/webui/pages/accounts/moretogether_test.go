// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"strings"
	"testing"
)

// On a phone the buttons of an account took three lines, and More had the third for itself. It stays with the action
// before it now, wherever the line ends.
func TestMoreStaysWithTheLastAction(t *testing.T) {
	app, api := household(t, checking(), savings())
	s := open(t, app, api, "/accounts?open=checking")
	s.WaitFor("the actions", has(s, "Move money"))
	together := s.QueryAll("[role=dialog] [data-button-row] > [data-with-more]")
	if len(together) != 1 {
		t.Fatalf("%d places keep More with an action, want 1", len(together))
	}
	if got := together[0].Text(); !strings.Contains(got, "Transactions") || !strings.Contains(got, "More") {
		t.Errorf("together are %q, want Transactions and More", got)
	}
}
