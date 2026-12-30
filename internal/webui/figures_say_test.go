// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"strings"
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

// Nothing is set aside on a card, so it cannot be too much.
func TestNothingIsSetAsideOnACard(t *testing.T) {
	c := atNoon(t)
	s := c.open(t, "/studio?view=figures", "en")
	if !s.try("button", "Accounts 102") {
		t.Fatal("no group of accounts")
	}
	_, after, ok := strings.Cut(oneLine(s.said()), "Ana Visa: set aside too much | ")
	if !ok {
		t.Fatal("no such figure")
	}
	mustSay(t, "Ana Visa: set aside too much", after[:80], "| $0 |")
}
