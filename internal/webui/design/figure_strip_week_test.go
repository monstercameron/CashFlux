// SPDX-License-Identifier: MIT

package design

import (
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
