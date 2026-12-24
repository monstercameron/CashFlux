// SPDX-License-Identifier: MIT

package backup

import (
	"testing"
	"time"
)

func TestParseCadence(t *testing.T) {
	tests := []struct {
		in   string
		want Cadence
	}{
		{"weekly", Weekly},
		{"WEEKLY", Weekly},
		{" Monthly ", Monthly},
		{"off", Off},
		{"", Off},
		{"yearly", Off}, // unknown → Off, never nags
		{"garbage", Off},
	}
	for _, tc := range tests {
		if got := ParseCadence(tc.in); got != tc.want {
			t.Errorf("ParseCadence(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSchedules(t *testing.T) {
	if !Weekly.Schedules() || !Monthly.Schedules() {
		t.Error("Weekly/Monthly should schedule")
	}
	if Off.Schedules() {
		t.Error("Off should not schedule")
	}
}

func TestDue(t *testing.T) {
	last := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		cadence Cadence
		last    time.Time
		now     time.Time
		want    bool
	}{
		{"off never due", Off, last, last.AddDate(1, 0, 0), false},
		{"weekly not yet", Weekly, last, last.AddDate(0, 0, 6), false},
		{"weekly exactly due", Weekly, last, last.AddDate(0, 0, 7), true},
		{"weekly overdue", Weekly, last, last.AddDate(0, 0, 20), true},
		{"monthly not yet", Monthly, last, last.AddDate(0, 0, 20), false},
		{"monthly exactly due", Monthly, last, last.AddDate(0, 1, 0), true},
		{"monthly overdue", Monthly, last, last.AddDate(0, 2, 0), true},
		{"never backed up, weekly on", Weekly, time.Time{}, last, true},
		{"never backed up, off", Off, time.Time{}, last, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Due(tc.cadence, tc.last, tc.now); got != tc.want {
				t.Errorf("Due(%s) = %v, want %v", tc.cadence, got, tc.want)
			}
		})
	}
}

func TestNextDue(t *testing.T) {
	last := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	if _, ok := NextDue(Off, last); ok {
		t.Error("Off should not schedule a next due")
	}
	if n, ok := NextDue(Weekly, last); !ok || !n.Equal(last.AddDate(0, 0, 7)) {
		t.Errorf("weekly NextDue = %v ok=%v", n, ok)
	}
	if n, ok := NextDue(Monthly, last); !ok || !n.Equal(last.AddDate(0, 1, 0)) {
		t.Errorf("monthly NextDue = %v ok=%v", n, ok)
	}
}

func TestDaysSince(t *testing.T) {
	last := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		last time.Time
		now  time.Time
		want int
	}{
		{"zero is unknown", time.Time{}, last, 0},
		{"same day", last, last.Add(3 * time.Hour), 0},
		{"ten days", last, last.AddDate(0, 0, 10), 10},
		{"future clamps to zero", last, last.AddDate(0, 0, -5), 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := DaysSince(tc.last, tc.now); got != tc.want {
				t.Errorf("DaysSince = %d, want %d", got, tc.want)
			}
		})
	}
}

// A month after a day that the next month lacks is its last day (#723). A backup that is still missing
// then is asked for from that day on, and a new one counts from its own day.
func TestAMonthAfterTheEndOfAMonth(t *testing.T) {
	for _, tc := range []struct{ last, before, due string }{
		{"2026-01-31 09:00", "2026-02-28 08:59", "2026-02-28 09:00"},
		{"2028-01-31 09:00", "2028-02-29 08:59", "2028-02-29 09:00"},
		{"2027-01-30 09:00", "2027-02-28 08:59", "2027-02-28 09:00"},
		{"2026-08-31 09:00", "2026-09-30 08:59", "2026-09-30 09:00"},
		{"2026-03-31 09:00", "2026-04-30 08:59", "2026-04-30 09:00"},
		{"2026-12-31 09:00", "2027-01-31 08:59", "2027-01-31 09:00"},
		{"2026-12-05 09:00", "2027-01-05 08:59", "2027-01-05 09:00"},
	} {
		if last := in(t, time.UTC, tc.last); Due(Monthly, last, in(t, time.UTC, tc.before)) || !Due(Monthly, last, in(t, time.UTC, tc.due)) {
			next, _ := NextDue(Monthly, last)
			t.Errorf("after %s it is due at %v, want %s", tc.last, next, tc.due)
		}
	}
}

// The days are those of the person, also when the backup was recorded in UTC, and the time of day stays
// when the clocks change: in New York they went forward on March 8, 2026, and back on November 1.
func TestTheCalendarIsThatOfThePerson(t *testing.T) {
	place, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("no time zones here")
	}
	for _, tc := range []struct {
		cadence           Cadence
		last, before, due string
		days              int
	}{
		{Monthly, "2026-01-31 22:00", "2026-02-28 21:59", "2026-02-28 22:00", 28}, // February 1 in UTC
		{Monthly, "2026-02-20 09:00", "2026-03-20 08:59", "2026-03-20 09:00", 28},
		{Monthly, "2026-10-31 09:00", "2026-11-30 08:59", "2026-11-30 09:00", 30},
		{Weekly, "2026-03-05 09:00", "2026-03-12 08:59", "2026-03-12 09:00", 7},
		{Weekly, "2026-10-29 09:00", "2026-11-05 08:59", "2026-11-05 09:00", 7},
	} {
		last, due := in(t, place, tc.last).UTC(), in(t, place, tc.due)
		if Due(tc.cadence, last, in(t, place, tc.before)) || !Due(tc.cadence, last, due) || DaysSince(last, due) != tc.days {
			t.Errorf("%s after %s: want %s, %d days later, not %d", tc.cadence, tc.last, tc.due, tc.days, DaysSince(last, due))
		}
	}
	// In the hour that the clocks leave out it is due once that hour is over at the latest.
	if last := in(t, place, "2026-02-08 02:30"); Due(Monthly, last, in(t, place, "2026-03-08 01:29")) || !Due(Monthly, last, in(t, place, "2026-03-08 03:30")) {
		t.Error("the hour that is left out moves the reminder")
	}
}

func in(t *testing.T, place *time.Location, at string) time.Time {
	t.Helper()
	out, err := time.ParseInLocation("2006-01-02 15:04", at, place)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
