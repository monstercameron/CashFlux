// SPDX-License-Identifier: MIT

package domain

import (
	"testing"
	"time"
)

func TestRecurringCadenceNextClampsShortMonthWithoutChangingDay(t *testing.T) {
	tests := []struct {
		name  string
		start time.Time
		want  string
	}{
		{"29th to leap February", time.Date(2024, time.January, 29, 0, 0, 0, 0, time.UTC), "2024-02-29"},
		{"30th to February", time.Date(2026, time.January, 30, 0, 0, 0, 0, time.UTC), "2026-02-28"},
		{"31st to February", time.Date(2026, time.January, 31, 9, 30, 0, 0, time.UTC), "2026-02-28"},
		{"stored February 28 remains day 28", time.Date(2026, time.February, 28, 0, 0, 0, 0, time.UTC), "2026-03-28"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CadenceMonthly.Next(tt.start).Format("2006-01-02"); got != tt.want {
				t.Fatalf("Next = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestRecurringCadenceNextKeepsLocalCalendarAndClock(t *testing.T) {
	loc := time.FixedZone("household", -5*60*60)
	start := time.Date(2026, time.January, 31, 21, 15, 17, 123, loc)
	want := time.Date(2026, time.February, 28, 21, 15, 17, 123, loc)
	if got := CadenceMonthly.Next(start); !got.Equal(want) || got.Location() != loc {
		t.Fatalf("Next = %s (%s), want %s (%s)", got, got.Location(), want, loc)
	}
}

func dates(days []time.Time) string {
	out := ""
	for i, d := range days {
		if i > 0 {
			out += " "
		}
		out += d.Format("2006-01-02")
	}
	return out
}

func utcDay(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// A bill due on the 31st used to stay on the 28th for good once it had passed February.
func TestAdvanceReturnsToTheLastDayAfterAShortMonth(t *testing.T) {
	r := Recurring{Cadence: CadenceMonthly, NextDue: utcDay(2027, time.December, 31)}
	var got []time.Time
	for range 6 {
		r = r.Advance()
		got = append(got, r.NextDue)
	}
	if want := "2028-01-31 2028-02-29 2028-03-31 2028-04-30 2028-05-31 2028-06-30"; dates(got) != want {
		t.Errorf("got  %s\nwant %s", dates(got), want)
	}
	leap := Recurring{Cadence: CadenceYearly, NextDue: utcDay(2024, time.February, 29)}
	got = nil
	for range 4 {
		leap = leap.Advance()
		got = append(got, leap.NextDue)
	}
	if want := "2025-02-28 2026-02-28 2027-02-28 2028-02-29"; dates(got) != want {
		t.Errorf("yearly: got %s, want %s", dates(got), want)
	}
	// Somebody moves the bill to the 10th: the day it used to have is over.
	r.NextDue = utcDay(2028, time.June, 10)
	if r = r.Advance(); r.DueDay != 0 || dates([]time.Time{r.NextDue}) != "2028-07-10" {
		t.Errorf("after the date was changed: %s, day %d", r.NextDue, r.DueDay)
	}
}

func TestDueDates(t *testing.T) {
	for _, tt := range []struct {
		cadence     RecurringCadence
		next        time.Time
		dueDay      int
		from, until time.Time
		want        string
	}{
		{CadenceMonthly, utcDay(2026, 2, 28), 31, utcDay(2025, 12, 31), utcDay(2026, 4, 30), "2025-12-31 2026-01-31 2026-02-28 2026-03-31 2026-04-30"},
		{CadenceQuarterly, utcDay(2026, 5, 31), 0, utcDay(2026, 1, 1), utcDay(2026, 12, 31), "2026-02-28 2026-05-31 2026-08-31 2026-11-30"},
		// Twice a month used to be stepped back by 15 days, which left the 1st and the 15th.
		{CadenceSemimonthly, utcDay(2026, 3, 15), 0, utcDay(2026, 1, 20), utcDay(2026, 4, 1), "2026-02-01 2026-02-15 2026-03-01 2026-03-15 2026-04-01"},
		// A first date that is neither is still a due date.
		{CadenceSemimonthly, utcDay(2026, 4, 5), 0, utcDay(2026, 3, 10), utcDay(2026, 5, 1), "2026-03-15 2026-04-05 2026-04-15 2026-05-01"},
		{CadenceBiweekly, utcDay(2026, 3, 13), 0, utcDay(2026, 2, 13), utcDay(2026, 3, 27), "2026-02-13 2026-02-27 2026-03-13 2026-03-27"},
		{CadenceWeekly, utcDay(2026, 3, 13), 0, utcDay(2026, 3, 14), utcDay(2026, 3, 19), ""},
		{"", utcDay(2026, 3, 13), 0, utcDay(2026, 3, 1), utcDay(2026, 3, 19), ""},
		{CadenceWeekly, time.Time{}, 0, utcDay(2026, 3, 1), utcDay(2026, 3, 19), ""},
	} {
		r := Recurring{Cadence: tt.cadence, NextDue: tt.next, DueDay: tt.dueDay}
		if got := dates(r.DueDates(tt.from, tt.until)); got != tt.want {
			t.Errorf("%s from %s:\n got %s\nwant %s", tt.cadence, dates([]time.Time{tt.next}), got, tt.want)
		}
	}
}

// Every cadence, from every day of four years including a leap year: stepping back undoes stepping
// forward, and a monthly item has exactly one date in every month, as late as its day allows.
func TestDueDatesKeepTheirRhythm(t *testing.T) {
	for start := utcDay(2025, 1, 1); start.Year() < 2029; start = start.AddDate(0, 0, 1) {
		for _, c := range []RecurringCadence{CadenceDaily, CadenceWeekly, CadenceBiweekly, CadenceMonthly, CadenceQuarterly, CadenceYearly} {
			r := Recurring{Cadence: c, NextDue: start}
			if back := r.DueBefore(r.DueAfter(start)); !back.Equal(start) {
				t.Fatalf("%s: %s came back as %s", c, start, back)
			}
			a := r.Advance()
			if want := r.DueAfter(r.DueAfter(start)); !a.Advance().NextDue.Equal(want) {
				t.Fatalf("%s from %s: advancing twice gave %s, want %s", c, start, a.Advance().NextDue, want)
			}
		}
		monthly := Recurring{Cadence: CadenceMonthly, NextDue: start}
		until := utcDay(start.Year()+1, start.Month(), 1).AddDate(0, 1, -1)
		all := monthly.DueDates(start, until)
		if len(all) != 13 {
			t.Fatalf("%s: %d dates in thirteen months", start, len(all))
		}
		for _, d := range all {
			if want := min(start.Day(), daysInMonth(d.Year(), d.Month())); d.Day() != want {
				t.Fatalf("%s: due on %s", start, d)
			}
		}
	}
}
