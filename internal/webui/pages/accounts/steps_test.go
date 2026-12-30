// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// TestTheListsComeAfterThePicture shows that the page can be used before the accounts are listed, so that a tap
// does not wait for all of them, that the archived ones come last, and that nothing is missing at the end.
func TestTheListsComeAfterThePicture(t *testing.T) {
	const address, inUse, putAway = "/accounts?archived=1", "Confirmed Mar 16", "Old Savings"
	old := savings()
	old.ID, old.Name, old.Archived = "old", putAway, true
	start := func(steps bool) *webuitest.Screen {
		held := checking()
		held.Institution = "Northern Bank" // so that there are two ways to group
		app, api := household(t, held, savings(), sapphire(), old)
		app.InSteps = steps
		return open(t, app, api, address)
	}
	s := start(false)
	s.WaitFor("all lists", has(s, inUse, putAway))
	want := s.Text()

	s = start(true)
	s.WaitFor("the answer and the tools", has(s, "1 of 3 balances needs confirming", "Bank"))
	s.WaitFor("the picture", func() bool { return len(s.QueryAll("svg")) > 0 })
	if now := s.Text(); strings.Contains(now, inUse) || strings.Contains(now, putAway) {
		t.Fatalf("everything was drawn at once:\n%s", now)
	}
	s.Rest()
	s.WaitFor("the same page as without steps", func() bool { return s.Text() == want })
}
