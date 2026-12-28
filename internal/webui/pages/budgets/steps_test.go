// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"strings"
	"testing"
)

// TestThePlanComesAfterTheBudgets shows that the page can be used before the plan is drawn, so that a tap
// does not wait for all of it, and that nothing is missing at the end.
func TestThePlanComesAfterTheBudgets(t *testing.T) {
	whole, api := household(t)
	s := open(t, whole, api, "/budgets")
	s.WaitFor("the plan", has(s, "Your plan", "No budget counts this"))
	want := s.Text()

	app, api := household(t)
	app.InSteps = true
	s = open(t, app, api, "/budgets")
	s.WaitFor("the budgets", has(s, "$172.00 of $600.00"))
	if strings.Contains(s.Text(), "No budget counts this") {
		t.Fatalf("everything was drawn at once:\n%s", s.Text())
	}
	s.Rest()
	s.WaitFor("the same page as without steps", func() bool { return s.Text() == want })
}
