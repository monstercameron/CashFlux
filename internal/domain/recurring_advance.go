// SPDX-License-Identifier: MIT

package domain

import (
	"slices"
	"time"
)

// Next returns the date one cadence step after from. Month-based cadences
// clamp to the same day where possible; weekly adds seven days. An unknown
// cadence is treated as monthly.
func (c RecurringCadence) Next(from time.Time) time.Time {
	switch c {
	case CadenceDaily:
		return from.AddDate(0, 0, 1)
	case CadenceWeekly:
		return from.AddDate(0, 0, 7)
	case CadenceBiweekly:
		return from.AddDate(0, 0, 14)
	case CadenceSemimonthly:
		if from.Day() < 15 {
			return time.Date(from.Year(), from.Month(), 15, from.Hour(), from.Minute(), from.Second(), from.Nanosecond(), from.Location())
		}
		return monthDate(from, 1, 1)
	case CadenceQuarterly:
		return monthDate(from, 3, from.Day())
	case CadenceYearly:
		return monthDate(from, 12, from.Day())
	default:
		return monthDate(from, 1, from.Day())
	}
}

// TimesAYear returns how often a cadence comes in a year. Like Next, it takes one it does not know
// as monthly.
func (c RecurringCadence) TimesAYear() int64 {
	switch c {
	case CadenceDaily:
		return 365
	case CadenceWeekly:
		return 52
	case CadenceBiweekly:
		return 26
	case CadenceSemimonthly:
		return 24
	case CadenceQuarterly:
		return 4
	case CadenceYearly:
		return 1
	default:
		return 12
	}
}

// Prev returns the date one cadence step before from. It mirrors Next's
// calendar arithmetic and clamps to the same day where possible.
func (c RecurringCadence) Prev(from time.Time) time.Time {
	switch c {
	case CadenceDaily:
		return from.AddDate(0, 0, -1)
	case CadenceWeekly:
		return from.AddDate(0, 0, -7)
	case CadenceBiweekly:
		return from.AddDate(0, 0, -14)
	case CadenceSemimonthly:
		if from.Day() >= 15 {
			return time.Date(from.Year(), from.Month(), 1, from.Hour(), from.Minute(), from.Second(), from.Nanosecond(), from.Location())
		}
		return monthDate(from, -1, 15)
	case CadenceQuarterly:
		return monthDate(from, -3, from.Day())
	case CadenceYearly:
		return monthDate(from, -12, from.Day())
	default:
		return monthDate(from, -1, from.Day())
	}
}

// monthDate advances or retreats by calendar months and clamps the requested
// day to the last day of the destination month.
func monthDate(from time.Time, months, anchorDay int) time.Time {
	destination := time.Date(from.Year(), from.Month()+time.Month(months), 1, from.Hour(), from.Minute(), from.Second(), from.Nanosecond(), from.Location())
	if last := daysInMonth(destination.Year(), destination.Month()); anchorDay > last {
		anchorDay = last
	}
	return time.Date(destination.Year(), destination.Month(), anchorDay, from.Hour(), from.Minute(), from.Second(), from.Nanosecond(), from.Location())
}

func daysInMonth(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// monthly reports whether the cadence keeps a day of the month.
func (c RecurringCadence) monthly() bool {
	switch c {
	case CadenceDaily, CadenceWeekly, CadenceBiweekly, CadenceSemimonthly:
		return false
	default:
		return true
	}
}

// dayOfMonth is the day the item falls on when the month is long enough. DueDay only counts while
// it agrees with NextDue, so a date that somebody has changed since wins.
func (r Recurring) dayOfMonth() int {
	day := r.NextDue.Day()
	if r.DueDay > day && day == daysInMonth(r.NextDue.Year(), r.NextDue.Month()) {
		return min(r.DueDay, 31)
	}
	return day
}

// DueAfter returns the due date that follows due. An item due on the 31st falls on the last day of
// a shorter month and on the 31st again after it.
func (r Recurring) DueAfter(due time.Time) time.Time { return r.step(due, r.Cadence.Next(due)) }

// DueBefore returns the due date that precedes due.
func (r Recurring) DueBefore(due time.Time) time.Time { return r.step(due, r.Cadence.Prev(due)) }

func (r Recurring) step(from, to time.Time) time.Time {
	if !r.Cadence.monthly() {
		return to
	}
	first := time.Date(to.Year(), to.Month(), 1, from.Hour(), from.Minute(), from.Second(), from.Nanosecond(), from.Location())
	return monthDate(first, 0, r.dayOfMonth())
}

// maxDueDates bounds how many dates DueDates returns and walks over, so a date from another century
// cannot keep it busy.
const maxDueDates = 2000

// DueDates returns the due dates from from to until, both included, before and after NextDue. An
// item without a cadence or a next due date has none.
func (r Recurring) DueDates(from, until time.Time) []time.Time {
	if r.Cadence == "" || r.NextDue.IsZero() {
		return nil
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

// Advance returns a copy with NextDue moved one cadence forward, as used after
// a due occurrence is posted.
func (r Recurring) Advance() Recurring { return r.DueOn(r.DueAfter(r.NextDue)) }

// DueOn returns a copy whose next due date is another one of its due dates.
func (r Recurring) DueOn(due time.Time) Recurring {
	r.DueDay, r.NextDue = r.dayToKeep(), due
	return r
}

// dayToKeep is the day of the month to remember, or 0 when every month has that day.
func (r Recurring) dayToKeep() int {
	if day := r.dayOfMonth(); r.Cadence.monthly() && day > 28 {
		return day
	}
	return 0
}
