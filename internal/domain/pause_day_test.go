// SPDX-License-Identifier: MIT

package domain

import (
	"testing"
	"time"
)

// A pause ends with the day that somebody chose, wherever they are. It ended with that day in
// Greenwich: in New York on the evening before, and in Auckland at one in the afternoon of the day itself (#720).
func TestAPauseEndsWithTheDayAtThePlace(t *testing.T) {
	first := time.Date(2026, time.April, 1, 0, 0, 0, 0, time.UTC)
	newYork, auckland := time.FixedZone("New York", -4*60*60), time.FixedZone("Auckland", 13*60*60)
	for name, c := range map[string]struct {
		now    time.Time
		paused bool
	}{
		"the evening before in New York": {time.Date(2026, time.March, 31, 22, 30, 0, 0, newYork), true},
		"the day itself in New York":     {time.Date(2026, time.April, 1, 0, 0, 0, 0, newYork), false},
		"the evening before in Auckland": {time.Date(2026, time.March, 31, 23, 59, 0, 0, auckland), true},
		"the day itself in Auckland":     {time.Date(2026, time.April, 1, 8, 0, 0, 0, auckland), false},
		"the day before in Greenwich":    {time.Date(2026, time.March, 31, 23, 59, 0, 0, time.UTC), true},
		"the day itself in Greenwich":    {first, false},
	} {
		goal, budget := Goal{PausedUntil: first}, Budget{TargetKind: TargetByDate, TargetSnoozedUntil: first}
		if goal.IsPaused(c.now) != c.paused || budget.TargetSnoozed(c.now) != c.paused || budget.TargetActive(c.now) == c.paused {
			t.Errorf("%s: goal paused %v, budget paused %v, want %v", name, goal.IsPaused(c.now), budget.TargetSnoozed(c.now), c.paused)
		}
		// Older versions stored the moment of the pause a few months on, with the zone it was in.
		goal.PausedUntil = time.Date(2026, time.April, 1, 21, 15, 0, 0, newYork)
		if goal.IsPaused(c.now) != c.paused {
			t.Errorf("%s: paused %v with a stored moment, want %v", name, goal.IsPaused(c.now), c.paused)
		}
	}
	if (Goal{}).IsPaused(first) || (Budget{}).TargetSnoozed(first) {
		t.Error("nothing is paused without a day")
	}
}
