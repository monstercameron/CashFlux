// SPDX-License-Identifier: MIT

package recurdiscover

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// payDays returns the first n days after a month's start on which an item with two days of the month comes.
func payDays(days domain.MonthDays, start time.Time, n int, paid func(time.Time) time.Time) []time.Time {
	item := domain.Recurring{Cadence: domain.CadenceSemimonthly, MonthDays: days, NextDue: start}
	return stepSeries(item.DueAfter(start), n, item.DueAfter, paid)
}

func onTime(day time.Time) time.Time { return day }

// fridayBefore is the day on which many employers pay when pay day is on a weekend.
func fridayBefore(day time.Time) time.Time {
	switch day.Weekday() {
	case time.Saturday:
		return day.AddDate(0, 0, -1)
	case time.Sunday:
		return day.AddDate(0, 0, -2)
	}
	return day
}

// mondayAfter is when many bills are charged that are due on a weekend.
func mondayAfter(day time.Time) time.Time {
	switch day.Weekday() {
	case time.Saturday:
		return day.AddDate(0, 0, 2)
	case time.Sunday:
		return day.AddDate(0, 0, 1)
	}
	return day
}

// TestTwiceAMonthIsNotEveryTwoWeeks covers pay on the 15th and the last day of the month, which was
// offered as "every two weeks": 26 paychecks a year instead of 24. Four payments on the 5th and the 20th
// can be exactly two weeks apart, and then they say so.
func TestTwiceAMonthIsNotEveryTwoWeeks(t *testing.T) {
	usual := domain.MonthDays{15, domain.LastDayOfMonth}
	for name, paid := range map[string]func(time.Time) time.Time{"on the day": onTime, "the Friday before": fridayBefore, "the Monday after": mondayAfter} {
		for _, days := range []domain.MonthDays{usual, {}, {10, 25}, {5, 20}} {
			for month := range 36 {
				start := d(2025, 1, 1).AddDate(0, month, 0).AddDate(0, 0, -1)
				for n := 4; n <= 24; n++ {
					got := detectRhythm(payDays(days, start, n, paid))
					exact := got.cadence == CadenceSemimonthly && got.monthDays == days
					switch {
					case got.cadence == CadenceBiweekly && (days == usual || offEveryTwoWeeks(payDays(days, start, n, paid)) > 0):
						t.Fatalf("%v %s, %d from %s: every two weeks", days, name, n, start.Format(time.DateOnly))
					case (days == usual || days == domain.MonthDays{}) && n >= 6 && !exact:
						t.Fatalf("%v %s, %d from %s: %v %v", days, name, n, start.Format(time.DateOnly), got.cadence, got.monthDays)
					case n == 24 && !exact:
						t.Fatalf("%v %s, a year from %s: %v %v", days, name, start.Format(time.DateOnly), got.cadence, got.monthDays)
					}
				}
			}
		}
	}
}

// TestEveryTwoWeeksStays checks every first day of two years. Few payments can look like the 1st and the
// 15th as well; then nothing is said, and six always tell.
func TestEveryTwoWeeksStays(t *testing.T) {
	for first := d(2025, 1, 1); first.Year() < 2027; first = first.AddDate(0, 0, 1) {
		for n := 3; n <= 24; n++ {
			dates := stepSeries(first, n, func(t time.Time) time.Time { return t.AddDate(0, 0, 14) })
			got := detectRhythm(dates).cadence
			if got != CadenceBiweekly && (n >= 6 || got != CadenceUnknown) {
				t.Fatalf("%d from %s: %v", n, first.Format(time.DateOnly), got)
			}
			if n < 8 {
				continue
			}
			// One payment came a day early, because of a holiday.
			dates[n/2] = dates[n/2].AddDate(0, 0, -1)
			if got := detectRhythm(dates).cadence; got != CadenceBiweekly {
				t.Fatalf("%d from %s with a holiday: %v", n, first.Format(time.DateOnly), got)
			}
		}
	}
}

// TestDayAroundTheEndOfAMonth covers a bill that is paid around the end of the month: it used to be
// "around the 15th", a day on which nothing was ever paid.
func TestDayAroundTheEndOfAMonth(t *testing.T) {
	for _, c := range []struct {
		dates       []time.Time
		day, postBy int
	}{
		{[]time.Time{d(2026, 4, 30), d(2026, 6, 1), d(2026, 6, 30), d(2026, 8, 1)}, 30, 1},
		{[]time.Time{d(2026, 1, 1), d(2026, 1, 30), d(2026, 3, 1), d(2026, 4, 1)}, 1, 1},
		{[]time.Time{d(2026, 1, 31), d(2026, 2, 28), d(2026, 3, 31), d(2026, 4, 30)}, 31, 31},
		{[]time.Time{d(2026, 1, 9), d(2026, 2, 9), d(2026, 3, 11), d(2026, 4, 9)}, 9, 11},
	} {
		if got := detectRhythm(c.dates); got.cadence != CadenceMonthly || got.anchorDay != c.day || got.postsBy != c.postBy {
			t.Errorf("%v: %v around %d, in by %d, want %d and %d", c.dates, got.cadence, got.anchorDay, got.postsBy, c.day, c.postBy)
		}
	}
	// The day is always one on which something was paid.
	for first := d(2025, 1, 1); first.Year() < 2027; first = first.AddDate(0, 0, 1) {
		for _, paid := range []func(time.Time) time.Time{onTime, fridayBefore, mondayAfter} {
			item := domain.Recurring{Cadence: domain.CadenceMonthly, NextDue: first}
			dates := stepSeries(first, 6, item.DueAfter, paid)
			got := detectRhythm(dates)
			paidOn := map[int]bool{}
			for _, date := range dates {
				paidOn[date.Day()] = true
			}
			if got.cadence != CadenceMonthly || !paidOn[got.anchorDay] || !paidOn[got.postsBy] {
				t.Fatalf("%v: %v around %d, in by %d", dates, got.cadence, got.anchorDay, got.postsBy)
			}
		}
	}
}

// TestStoppedStepsByTheEvidence covers a payment that came on the 10th and the 25th: on March 8 only the
// one of February 25 is missing, and the 1st and the 15th made it two.
func TestStoppedStepsByTheEvidence(t *testing.T) {
	for name, c := range map[string]struct {
		seen   Evidence
		now    time.Time
		missed int
		first  time.Time
	}{
		"the 10th and the 25th, one is missing": {Evidence{Cadence: CadenceSemimonthly, MonthDays: domain.MonthDays{10, 25}, LastSeen: d(2026, 2, 10)}, d(2026, 3, 8), 0, time.Time{}},
		"the 10th and the 25th, two":            {Evidence{Cadence: CadenceSemimonthly, MonthDays: domain.MonthDays{10, 25}, LastSeen: d(2026, 2, 9)}, d(2026, 3, 17), 2, d(2026, 2, 25)},
		"the 1st and the 15th":                  {Evidence{Cadence: CadenceSemimonthly, LastSeen: d(2026, 2, 15)}, d(2026, 3, 22), 2, d(2026, 3, 1)},
		"the 31st, seen last in February":       {Evidence{Cadence: CadenceMonthly, AnchorDay: 31, LastSeen: d(2026, 2, 28)}, d(2026, 5, 6), 0, time.Time{}},
		"the 31st, two":                         {Evidence{Cadence: CadenceMonthly, AnchorDay: 31, LastSeen: d(2026, 2, 28)}, d(2026, 5, 7), 2, d(2026, 3, 31)},
	} {
		got, ok := DetectStopped("pay", c.seen, c.now, 7)
		if ok != (c.missed > 0) || got.MissedCount != c.missed || !got.NextExpected.Equal(c.first) {
			t.Errorf("%s: %v %+v", name, ok, got)
		}
	}
}
