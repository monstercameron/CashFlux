// SPDX-License-Identifier: MIT

package duedate

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
)

// "Next friday" on a Friday was two weeks away, and "next monday" on that day ten days.
func TestNextWeekdayIsInTheWeekAfterThisOne(t *testing.T) {
	friday := day(2026, time.August, 14)
	for text, want := range map[string]time.Time{
		"next friday": day(2026, time.August, 21), "next monday": day(2026, time.August, 17), "next saturday": day(2026, time.August, 22),
	} {
		if got := Parse("dentist "+text, friday).Due; !got.Equal(want) {
			t.Errorf("%s on a Friday is %v, want %v", text, got, want)
		}
	}
	for _, start := range []time.Weekday{time.Sunday, time.Monday, time.Saturday} {
		how := How{WeekStart: start}
		for ahead := range 7 {
			now := friday.AddDate(0, 0, ahead)
			first := dateutil.WeekStart(now, start).AddDate(0, 0, 7)
			for wd := time.Sunday; wd <= time.Saturday; wd++ {
				text := "dentist next " + strings.ToLower(wd.String())
				for _, got := range []Draft{how.Parse(text, now), how.ParsePast(text, now)} {
					if got.Due.Weekday() != wd || got.Due.Before(first) || !got.Due.Before(first.AddDate(0, 0, 7)) || got.Title != "dentist" {
						t.Errorf("%q on %v, weeks from %v: %v, %q", text, now, start, got.Due, got.Title)
					}
				}
			}
		}
	}
}
