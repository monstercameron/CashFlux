// SPDX-License-Identifier: MIT

package domain

import (
	"math/rand/v2"
	"testing"
	"time"
)

// Twice a month is the 1st and the 15th of every month, whatever its length and in leap years too.
func TestTwiceAMonthIsTheFirstAndTheFifteenth(t *testing.T) {
	item := Recurring{Cadence: CadenceSemimonthly, NextDue: utcDay(2028, 7, 15)}
	all := item.DueDates(utcDay(2024, 1, 1), utcDay(2033, 12, 31))
	if len(all) != 240 {
		t.Fatalf("%d dates in 120 months", len(all))
	}
	for i, due := range all {
		if want := utcDay(2024, time.Month(1+i/2), 1+i%2*14); !due.Equal(want) {
			t.Fatalf("date %d is %s, want %s", i, due, want)
		}
	}
}

// The calendar days of a bill do not depend on the time of the day or the time zone it was saved with, and
// neither of the two changes.
func TestDueDatesAreTheSameInEveryTimeZone(t *testing.T) {
	r := rand.New(rand.NewPCG(316, 1))
	for range 3000 {
		first := utcDay(2024, 1, 1).AddDate(0, 0, r.IntN(1500))
		zone := time.FixedZone("somewhere", 900*(r.IntN(105)-48)) // from 12 hours behind to 14 ahead
		at := time.Date(first.Year(), first.Month(), first.Day(), r.IntN(24), r.IntN(60), r.IntN(60), 0, zone)
		for _, cadence := range Cadences() {
			here, there := Recurring{Cadence: cadence, NextDue: first}, Recurring{Cadence: cadence, NextDue: at}
			for range 14 {
				here, there = here.Advance(), there.Advance()
				if want, got := here.NextDue.Format(time.DateOnly), there.NextDue.Format(time.DateOnly); got != want ||
					there.NextDue.Format(time.TimeOnly) != at.Format(time.TimeOnly) || there.NextDue.Location() != zone {
					t.Fatalf("%s from %s: due on %s, in UTC on %s", cadence, at, there.NextDue, want)
				}
			}
		}
	}
}
