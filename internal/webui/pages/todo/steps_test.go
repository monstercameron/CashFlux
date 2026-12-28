// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package todo_test

import (
	"strings"
	"testing"
)

// TestTheListComesAfterTheTools shows that the page can be used before the list is drawn, so that a tap does
// not wait for both, and that nothing is missing at the end.
func TestTheListComesAfterTheTools(t *testing.T) {
	whole, api := household(t, task("Pay the bill", due(0)), task("Buy filters"))
	s := open(t, whole, api, "/todo")
	s.WaitFor("the list", has(s, "Buy filters"))
	want := s.Text()

	app, api := household(t, task("Pay the bill", due(0)), task("Buy filters"))
	app.InSteps = true
	s = open(t, app, api, "/todo")
	s.WaitFor("the tools", has(s, "Board"))
	if strings.Contains(s.Text(), "Buy filters") {
		t.Fatalf("the list was drawn with the tools:\n%s", s.Text())
	}
	s.Rest()
	s.WaitFor("the same page as without steps", func() bool { return s.Text() == want })
}
