// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"strings"
	"testing"
)

// tick presses the last radio button or checkbox with this value.
func (s *livedScreen) tick(kind, value string) {
	s.tb.Helper()
	all := s.QueryAll(`input[type="` + kind + `"]`)
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].Value() == value {
			s.user.Click(all[i])
			s.settle()
			return
		}
	}
	s.tb.Fatalf("no %s %q", kind, value)
}

// Of the $288.91 at Warehouse Club $93.17 are for Ben. A tile with the largest payments of Ben shows those and puts
// the $96.13 at Game Hut first, as Transactions and Reports do.
func TestATileOfAPersonHasTheirPartOfAPayment(t *testing.T) {
	c := atNoon(t)
	mustSay(t, "Transactions", c.says(t, "/transactions?month=2026-03&member=ben"), "−$93.17")
	s := c.open(t, "/studio?edit=new&from=largest&view=tiles", "en")
	s.tick("radio", "ben")
	s.tick("checkbox", "home")
	s.press("button", "Save tile")
	_, tile, ok := strings.Cut(oneLine(c.open(t, "/", "en").said()), "Largest payments this month | Only Ben | ")
	if !ok {
		t.Fatal("Home has no tile")
	}
	tile = tile[:min(len(tile), 500)]
	mustSay(t, "the tile", tile, "−$93.17")
	mustSay(t, "the tile", tile, "Part of −$288.91")
	if i, j := strings.Index(tile, "Game Hut"), strings.Index(tile, "Warehouse Club"); i < 0 || i > j {
		t.Errorf("the largest payment of Ben is $96.13 at Game Hut, the tile begins with %q", tile[:60])
	}
}
