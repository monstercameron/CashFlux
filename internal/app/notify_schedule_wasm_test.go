// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"testing"
	"time"
)

// When the check for alerts comes back, the next day has just begun, also in a night without a midnight.
func TestAlertsAreLookedForOnTheNextDay(t *testing.T) {
	for _, c := range []struct{ place, now, next string }{
		{"America/New_York", "2026-03-18 22:30", "2026-03-19 00:00"},
		{"America/New_York", "2026-03-07 09:00", "2026-03-08 00:00"},
		{"America/Santiago", "2026-09-05 20:00", "2026-09-06 01:00"},
		{"America/Santiago", "2026-04-04 20:00", "2026-04-05 00:00"},
		{"Pacific/Auckland", "2026-12-31 23:59", "2027-01-01 00:00"},
	} {
		home, err := time.LoadLocation(c.place)
		if err != nil {
			t.Fatal(err)
		}
		now, err := time.ParseInLocation("2006-01-02 15:04", c.now, home)
		if err != nil {
			t.Fatal(err)
		}
		if got := now.Add(untilNextDay(now)).Format("2006-01-02 15:04"); got != c.next {
			t.Errorf("%s in %s: looked for at %s, not %s", c.now, c.place, got, c.next)
		}
	}
}
