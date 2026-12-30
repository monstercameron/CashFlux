// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import "testing"

// "No money in or out this month" stood alone below a balance that somebody had corrected this month.
func TestTheDetailsNameACorrectionOfThisMonth(t *testing.T) {
	for _, c := range []struct{ id, field, now, says string }{
		{"checking", "Balance of Everyday Checking", "2,541.18", "The balance was corrected this month: $110 more."},
		{"checking", "Balance of Everyday Checking", "2,400", "The balance was corrected this month: $31.18 less."},
		{"sapphire", "Balance of Sapphire Card", "700", "What you owe was corrected this month: $87.60 more."},
		{"sapphire", "Balance of Sapphire Card", "600", "What you owe was corrected this month: $12.40 less."},
	} {
		app, api := household(t, checking(), sapphire())
		s := open(t, app, api, "/accounts?open="+c.id)
		s.WaitFor("a month without anything", has(s, "No money in or out this month."))
		if has(s, "was corrected this month")() {
			t.Error("a correction is named that nobody made")
		}
		inDrawer(s, "Update balance")
		enter(s, c.field, c.now)
		s.PressInDrawer("Save")
		s.WaitFor(c.says, has(s, "No money in or out this month. "+c.says))
	}
}
