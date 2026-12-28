// SPDX-License-Identifier: MIT

package domain

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

// walked are the due dates from one day to another, found one step after the other. It is what DueDates means.
func walked(r Recurring, from, until time.Time) []time.Time {
	if !r.CancelledOn.IsZero() && until.After(r.lastDay()) {
		until = r.lastDay()
	}
	var out []time.Time
	for i, due := 0, r.DueBefore(r.NextDue); i < maxDueDates && !due.Before(from); i, due = i+1, r.DueBefore(due) {
		if !due.After(until) {
			out = append(out, due)
		}
	}
	slices.Reverse(out)
	for i, due := 0, r.NextDue; i < maxDueDates && !due.After(until); i, due = i+1, r.DueAfter(due) {
		if !due.Before(from) {
			out = append(out, due)
		}
	}
	return out
}

func TestDueDatesFarAwayAreThoseOfEveryStep(t *testing.T) {
	random := rand.New(rand.NewPCG(8, 11))
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	cadences := append(Cadences(), "unknown")
	some := 0
	for range 20_000 {
		zone := time.UTC
		if random.IntN(5) == 0 {
			zone = berlin
		}
		at := func(years int) time.Time {
			return time.Date(2026-years+random.IntN(2*years+1), 1, 1+random.IntN(366), random.IntN(24), random.IntN(60), 0, 0, zone)
		}
		item := Recurring{Cadence: cadences[random.IntN(len(cadences))], NextDue: at(6), DueDay: random.IntN(33)}
		if item.Cadence == CadenceSemimonthly && random.IntN(2) == 0 {
			item.MonthDays = MonthDays{1 + random.IntN(14), 15 + random.IntN(17)}
		}
		if random.IntN(4) == 0 {
			item.CancelledOn = at(6)
		}
		from := at(12)
		if random.IntN(50) == 0 {
			from = at(400) // where maxDueDates ends the search
		}
		until := from.AddDate(0, 0, random.IntN(100)-3)
		got, want := item.DueDates(from, until), walked(item, from, until)
		if !slices.Equal(got, want) {
			t.Fatalf("%+v from %v until %v\n got %v\nwant %v", item, from, until, got, want)
		}
		if len(want) > 0 {
			some++
		}
	}
	if some < 5_000 {
		t.Fatalf("only %d questions had a due date", some)
	}
}

// A debt asks for every month of ten years on its own. Walking there from the next due date each time took 7,000 steps.
func TestAFarMonthTakesNoWalk(t *testing.T) {
	item := Recurring{Cadence: CadenceMonthly, NextDue: time.Date(2036, 1, 31, 0, 0, 0, 0, time.UTC)}
	steps, due := item.skip(-1, item.NextDue, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if want := time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC); steps != 118 || !due.Equal(want) {
		t.Fatalf("%d steps to %v, want 118 to %v", steps, due, want)
	}
}
