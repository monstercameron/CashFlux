// SPDX-License-Identifier: MIT

package domain

import (
	"time"
)

// LastDayOfMonth, as one of the MonthDays, is the last day of every month, also of a shorter one.
const LastDayOfMonth = 31

// lastFirstDay is the latest day that the first of two MonthDays can be. In a February both would
// otherwise fall on the 28th.
const lastFirstDay = 27

// MonthDays are the two days of the month on which something comes that comes twice a month, the
// earlier one first. A day that a month does not have is its last day. Empty stands for the 1st and
// the 15th, and so do days that cannot be.
type MonthDays [2]int

// firstAndFifteenth are the days that every item had before the two could be chosen.
var firstAndFifteenth = MonthDays{1, 15}

// MonthDaysOf returns two days in the order of the month, and false when they cannot be the two days
// of an item. The 1st and the 15th come back as the empty value, which means just them.
func MonthDaysOf(one, other int) (MonthDays, bool) {
	days := MonthDays{min(one, other), max(one, other)}
	if days == firstAndFifteenth || !days.possible() {
		return MonthDays{}, days.possible()
	}
	return days, true
}

// possible reports whether these are two days, the earlier one first, that are two dates in every month.
func (d MonthDays) possible() bool {
	return 1 <= d[0] && d[0] <= lastFirstDay && d[0] < d[1] && d[1] <= LastDayOfMonth
}

// MonthDaysAround returns the two days of an item of which only one is known: the other is half a
// month away. The 1st and the end of a month go with the 15th.
func MonthDaysAround(day int) MonthDays {
	other := day + 15
	switch {
	case day == 1, day >= 30:
		other = 15
	case day > 15:
		other = day - 15
	case day == 15:
		other = 1
	}
	days, _ := MonthDaysOf(day, other)
	return days
}

// Days returns the two days themselves: the 1st and the 15th for the empty value and for days that
// cannot be.
func (d MonthDays) Days() (first, second int) {
	if d.possible() {
		return d[0], d[1]
	}
	return firstAndFifteenth[0], firstAndFifteenth[1]
}

// Have reports whether a date is one of the two days in its month.
func (d MonthDays) Have(date time.Time) bool {
	first, second := d.Days()
	return date.Day() == monthDate(date, 0, first).Day() || date.Day() == monthDate(date, 0, second).Day()
}

// OnOrAfter returns the first date from a day on that is one of the two days.
func (d MonthDays) OnOrAfter(day time.Time) time.Time {
	if d.Have(day) {
		return day
	}
	return d.after(day)
}

// Nearest returns the date closest to a day that is one of the two days: the earlier one when two are
// just as close.
func (d MonthDays) Nearest(day time.Time) time.Time {
	if d.Have(day) {
		return day
	}
	before, after := d.before(day), d.after(day)
	if after.Sub(day) < day.Sub(before) {
		return after
	}
	return before
}

// after is the first of the two days that comes after a date. TwiceAfter in
// formal/lean/CashFlux/Coming.lean is the proof of it.
func (d MonthDays) after(date time.Time) time.Time {
	first, second := d.Days()
	for _, day := range []time.Time{monthDate(date, 0, first), monthDate(date, 0, second)} {
		if day.After(date) {
			return day
		}
	}
	return monthDate(date, 1, first)
}

// before is the last of the two days that comes before a date.
func (d MonthDays) before(date time.Time) time.Time {
	first, second := d.Days()
	for _, day := range []time.Time{monthDate(date, 0, second), monthDate(date, 0, first)} {
		if day.Before(date) {
			return day
		}
	}
	return monthDate(date, -1, second)
}

// ownDays returns the MonthDays of an item that comes twice a month on days of its own.
func (r Recurring) ownDays() (MonthDays, bool) {
	return r.MonthDays, r.Cadence == CadenceSemimonthly && r.MonthDays.possible()
}
