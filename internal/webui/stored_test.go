// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"regexp"
	"testing"
)

// What is stored names a day in full, because "Monday" is another day a week later.
func TestAStoredTextNamesTheDay(t *testing.T) {
	c := atNoon(t)
	before := c.books()
	c.open(t, "/recurring?pay=gym&due=2026-03-23", "en").press("button", "Record payment")
	diff := changedIn(before, c.books())
	mustSay(t, "the stored payment", diff, "Note: Due Mar 23, 2026")
	if found := regexp.MustCompile(`(?i)\b(today|yesterday|tomorrow|monday|this month)\b`).FindString(diff); found != "" {
		t.Errorf("%q is stored in %s", found, diff)
	}
}
