// SPDX-License-Identifier: MIT

package domain

import (
	"testing"
	"time"
)

func TestCovers(t *testing.T) {
	ev := Event{Start: eventDay(2026, 6, 1), End: eventDay(2026, 6, 10)}
	open := Event{Start: eventDay(2026, 6, 1)}
	cases := []struct {
		name string
		ev   Event
		when time.Time
		want bool
	}{
		{"before start", ev, eventDay(2026, 5, 31), false},
		{"on start", ev, eventDay(2026, 6, 1), true},
		{"inside", ev, eventDay(2026, 6, 5), true},
		{"on the last day", ev, eventDay(2026, 6, 10), true},
		{"late on the last day", ev, eventDay(2026, 6, 10).Add(23 * time.Hour), true},
		{"after end", ev, eventDay(2026, 6, 11), false},
		{"open ended after", open, eventDay(2027, 1, 1), true},
		{"open ended before", open, eventDay(2025, 1, 1), false},
	}
	for _, c := range cases {
		if got := c.ev.Covers(c.when); got != c.want {
			t.Errorf("%s: Covers=%v want %v", c.name, got, c.want)
		}
	}
}

func eventDay(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
