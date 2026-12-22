// SPDX-License-Identifier: MIT

package dateutil

import (
	"testing"
	"time"
	_ "time/tzdata" // some machines have no time zones of their own
)

// The moment before a day begins is on the day before, in every zone and on every day of the year.
func TestDayBegins(t *testing.T) {
	for _, name := range []string{"UTC", "America/New_York", "Europe/Berlin", "America/Santiago", "America/Havana", "Africa/Cairo", "Australia/Lord_Howe", "Pacific/Kiritimati"} {
		loc, err := time.LoadLocation(name)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, time.January, 1, 22, 30, 0, 0, loc)
		for days := range 400 {
			begins := DayBegins(now, days)
			day := time.Date(2026, time.January, 1+days, 0, 0, 0, 0, time.UTC)
			if !CalendarDayUTC(begins).Equal(day) || !CalendarDayUTC(begins.Add(-time.Second)).Equal(day.AddDate(0, 0, -1)) {
				t.Errorf("in %s, %v begins at %v", name, day.Format(time.DateOnly), begins)
			}
		}
	}
	loc, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Fatal(err)
	}
	if got := DayBegins(time.Date(2026, time.September, 5, 12, 0, 0, 0, loc), 1); got.Format("2006-01-02 15:04") != "2026-09-06 01:00" {
		t.Errorf("the day without a midnight begins at %v", got)
	}
}
