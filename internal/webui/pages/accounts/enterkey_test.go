// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// Two quick presses of Enter on "Update balances" opened the form and confirmed the first balance, which nobody had
// looked at. Now Enter in the empty field goes to the button that says so, and with an amount it saves as before.
func TestEnterSaysStillRightBeforeItDoes(t *testing.T) {
	for address, c := range map[string]struct{ field, button string }{
		"/accounts?open=confirm":     {"Everyday Checking", "Everyday Checking is still right"},
		"/accounts?confirm=checking": {"Balance of Everyday Checking", "Still right"},
	} {
		app, api := household(t, old(checking()), old(savings()))
		s := open(t, app, api, address)
		s.WaitFor("the field", has(s, "$2,431.18"))
		if !enterIn(s, c.field) {
			t.Errorf("%s: Enter in the empty field sends off the form", address)
		}
		s.WaitFor("the button to have the focus", func() bool {
			id, _ := s.Find("button", c.button).Attr("id") // the button of a form has none
			return s.FocusedID() == id
		})
		if got := stored(t, app, "checking").BalanceAsOf; !got.Equal(old(checking()).BalanceAsOf) {
			t.Errorf("%s: the balance is confirmed at %v", address, got)
		}
		enter(s, c.field, "2,500")
		if enterIn(s, c.field) {
			t.Errorf("%s: Enter does not save an amount that was typed", address)
		}
	}
}

// enterIn presses Enter in a field and reports whether the page kept the browser from sending off the form.
func enterIn(s *webuitest.Screen, label string) (kept bool) {
	return s.Field(label).DispatchEventData("keydown", testkit.EventData{Key: "Enter"})
}
