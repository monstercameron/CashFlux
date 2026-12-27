// SPDX-License-Identifier: MIT

package budgeting

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
)

// CountedUntil returns the day before which transactions count in the days from start to before end. What is
// dated after today is listed and never counted: a period that runs counts up to today, one that is over counts
// whole, and one that has not begun counts nothing. now is the wall clock of the household; without it all counts.
//
// Every sum over transactions in this package follows this rule in one of three ways. What evaluates a budget for
// a ViewInput cuts off itself. What takes start and end counts all of these days, and its caller passes this day
// as the end. What learns from the past looks at complete periods before now only. See CashFlux.CarryOver in
// formal/lean.
func CountedUntil(start, end, now time.Time) time.Time {
	if now.IsZero() {
		return end
	}
	tomorrow := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, start.Location())
	switch {
	case tomorrow.Before(start):
		return start
	case tomorrow.Before(end):
		return tomorrow
	}
	return end
}

// countedBy reports whether a day is not after today.
func countedBy(day, now time.Time) bool {
	return now.IsZero() || !dateutil.CalendarDayUTC(day).After(dateutil.WallClockUTC(now))
}
