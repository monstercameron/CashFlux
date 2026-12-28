// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package allocate_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// TestThePageIsDrawnInSteps shows that the question and the button to share out are there before the places
// and the rules are drawn, so that a tap does not wait for all of it, and that nothing is missing at the end.
func TestThePageIsDrawnInSteps(t *testing.T) {
	const address = "/allocate?amount=500.00"
	whole := webuitest.New(t)
	s := open(t, whole, newFake(whole), address)
	s.WaitFor("the rules", has(s, "How it is shared"))
	want := s.Text()

	app := webuitest.New(t)
	app.InSteps = true
	s = open(t, app, newFake(app), address)
	s.WaitFor("the button", has(s, "Share out $500"))
	first := s.Text()
	if strings.Contains(first, "How it is shared") || len(first) >= len(want) {
		t.Fatalf("everything was drawn at once:\n%s", first)
	}
	s.Rest()
	s.WaitFor("the same page as without steps", func() bool { return s.Text() == want })
}
