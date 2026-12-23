// SPDX-License-Identifier: MIT

package balancesheet

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
)

// Opens returns the day a history of so many months begins, the month of last included: the first of a
// month, or the first record when that is later. Nothing is known about the days before it, although
// every balance can be worked out for them.
func Opens(first, last time.Time, months int) time.Time {
	if from := dateutil.AddMonths(dateutil.MonthStart(last), 1-months); from.After(first) {
		return from
	}
	return first
}

// Moments returns the days before end whose beginning a history shows: from, then the first of the
// month every so many months, or every day when months is zero.
func Moments(from, end time.Time, months int) []time.Time {
	var out []time.Time
	next := func(day time.Time) time.Time { return day.AddDate(0, 0, 1) }
	if months > 0 {
		next = func(day time.Time) time.Time { return dateutil.AddMonths(dateutil.MonthStart(day), months) }
	}
	for day := from; day.Before(end); day = next(day) {
		out = append(out, day)
	}
	return out
}
