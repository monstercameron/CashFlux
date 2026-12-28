// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"testing"
)

// figure is what Studio says of a figure.
func figure(t *testing.T, c *lived, id string) string {
	return oneLine(drawerOf(c.open(t, "/studio?view=figures&open="+id, "en").said()))
}

// Money went out 15 times in March, once of it in CHF. The $18.73 that Fresh Market gave back is no payment.
func TestMoneyBackIsNoExpense(t *testing.T) {
	c := atNoon(t)
	mustSay(t, "Studio", figure(t, c, "expense_count"), "Number of expenses is 15.")
}
