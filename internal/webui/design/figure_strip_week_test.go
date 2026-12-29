// SPDX-License-Identifier: MIT

package design

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"
)

func TestStripBeforeHonorsWeekStart(t *testing.T) {
	// 2026-12-01 is Tuesday (Weekday = 2).
	dec1 := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		ws   time.Weekday
		want int
	}{
		{"sunday", time.Sunday, 2},     // Sun=0, Mon=1, Tue=2
		{"monday", time.Monday, 1},     // Mon=0, Tue=1
		{"saturday", time.Saturday, 3}, // Sat=0, Sun=1, Mon=2, Tue=3
	}
	for _, tc := range cases {
		ws := tc.ws
		s := &stripPicture{StripOpts: StripOpts{Month: rx.Const(dec1), WeekStart: &ws}}
		if got := s.before(rx.Untracked()); got != tc.want {
			t.Errorf("%s: before(2026-12-01) = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestStripNarrowUsesSevenColumnsAndNoWrap(t *testing.T) {
	var grid, cell, under strings.Builder
	for _, e := range stripGrid.Sheet().StyleEntries() {
		grid.WriteString(strings.ReplaceAll(e.CSS, " ", ""))
	}
	for _, e := range stripCell.Sheet().StyleEntries() {
		cell.WriteString(strings.ReplaceAll(e.CSS, " ", ""))
	}
	for _, e := range stripUnder.Sheet().StyleEntries() {
		under.WriteString(strings.ReplaceAll(e.CSS, " ", ""))
	}
	if !strings.Contains(grid.String(), "(max-width:22rem)") || !strings.Contains(grid.String(), "repeat(7,minmax(0,1fr))") {
		t.Errorf("stripGrid missing 7-column narrow query: %s", grid.String())
	}
	if !strings.Contains(cell.String(), "(max-width:22rem)") || !strings.Contains(cell.String(), `[data-place="8"]{grid-column-start:1}`) {
		t.Errorf("stripCell missing mod-7 placement for narrow query: %s", cell.String())
	}
	if !strings.Contains(under.String(), "white-space:nowrap") {
		t.Errorf("stripUnder missing white-space:nowrap: %s", under.String())
	}
}
