// SPDX-License-Identifier: MIT

package domain

import (
	"slices"
	"time"
)

// Two cadences besides those of RecurringCadence in entities.go.
const (
	CadenceFourWeeks  RecurringCadence = "every-4-weeks" // 13 times a year, on the same day of the week
	CadenceTwiceAYear RecurringCadence = "twice-a-year"
)

// Cadences returns every cadence, the most frequent first.
func Cadences() []RecurringCadence {
	return []RecurringCadence{CadenceDaily, CadenceWeekly, CadenceBiweekly, CadenceFourWeeks, CadenceSemimonthly,
		CadenceMonthly, CadenceQuarterly, CadenceTwiceAYear, CadenceYearly}
}

// Known reports whether c is one of Cadences.
func (c RecurringCadence) Known() bool { return slices.Contains(Cadences(), c) }

// Months returns how many months lie between two due dates of a cadence that keeps its day of the
// month: 1, 3, 6 or 12. It is zero for the others, and 1 for one it does not know.
func (c RecurringCadence) Months() int {
	switch c {
	case CadenceDaily, CadenceWeekly, CadenceBiweekly, CadenceFourWeeks, CadenceSemimonthly:
		return 0
	case CadenceQuarterly:
		return 3
	case CadenceTwiceAYear:
		return 6
	case CadenceYearly:
		return 12
	default:
		return 1
	}
}

// Days returns how many days lie between two due dates, or zero for a cadence that follows the months.
func (c RecurringCadence) Days() int {
	switch c {
	case CadenceDaily:
		return 1
	case CadenceWeekly:
		return 7
	case CadenceBiweekly:
		return 14
	case CadenceFourWeeks:
		return 28
	default:
		return 0
	}
}

// Next returns the date one cadence step after from. Month-based cadences
// clamp to the same day where possible; weekly adds seven days. An unknown
// cadence is treated as monthly.
func (c RecurringCadence) Next(from time.Time) time.Time {
	if days := c.Days(); days > 0 {
		return from.AddDate(0, 0, days)
	}
	if months := c.Months(); months > 0 {
		return monthDate(from, months, from.Day())
	}
	if from.Day() < 15 {
		return time.Date(from.Year(), from.Month(), 15, from.Hour(), from.Minute(), from.Second(), from.Nanosecond(), from.Location())
	}
	return monthDate(from, 1, 1)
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
	case CadenceFourWeeks:
		return 13
	case CadenceSemimonthly:
		return 24
	case CadenceQuarterly:
		return 4
	case CadenceTwiceAYear:
		return 2
	case CadenceYearly:
		return 1
	default:
		return 12
	}
}

// Prev returns the date one cadence step before from. It mirrors Next's
// calendar arithmetic and clamps to the same day where possible.
func (c RecurringCadence) Prev(from time.Time) time.Time {
	if days := c.Days(); days > 0 {
		return from.AddDate(0, 0, -days)
	}
	if months := c.Months(); months > 0 {
		return monthDate(from, -months, from.Day())
	}
	if from.Day() >= 15 {
		return time.Date(from.Year(), from.Month(), 1, from.Hour(), from.Minute(), from.Second(), from.Nanosecond(), from.Location())
	}
	return monthDate(from, -1, 15)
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
// a shorter month and on the 31st again after it. One that comes twice a month falls on its MonthDays.
func (r Recurring) DueAfter(due time.Time) time.Time {
	if days, own := r.ownDays(); own {
		return days.after(due)
	}
	return r.step(due, r.Cadence.Next(due))
}

// DueBefore returns the due date that precedes due.
func (r Recurring) DueBefore(due time.Time) time.Time {
	if days, own := r.ownDays(); own {
		return days.before(due)
	}
	return r.step(due, r.Cadence.Prev(due))
}

func (r Recurring) step(from, to time.Time) time.Time {
	if r.Cadence.Months() == 0 {
		return to
	}
	first := time.Date(to.Year(), to.Month(), 1, from.Hour(), from.Minute(), from.Second(), from.Nanosecond(), from.Location())
	return monthDate(first, 0, r.dayOfMonth())
}

// maxDueDates bounds how many dates DueDates returns and walks over, so a date from another century
// cannot keep it busy.
const maxDueDates = 2000

// DueDates returns the days of the rhythm from from to until, both included, before and after NextDue.
// They name the payments; Payments has the days on which those are due, when somebody moved one. An
// item without a cadence or a next due date has none, and a cancelled one none after the day it was
// cancelled.
func (r Recurring) DueDates(from, until time.Time) []time.Time {
	if r.Cadence == "" || r.NextDue.IsZero() {
		return nil
	}
	if !r.CancelledOn.IsZero() && until.After(r.lastDay()) {
		until = r.lastDay()
	}
	var out []time.Time
	for i, due := r.skip(-1, r.DueBefore(r.NextDue), until); i < maxDueDates && !due.Before(from); i, due = i+1, r.DueBefore(due) {
		if !due.After(until) {
			out = append(out, due)
		}
	}
	slices.Reverse(out)
	for i, due := r.skip(1, r.NextDue, from); i < maxDueDates && !due.After(until); i, due = i+1, r.DueAfter(due) {
		if !due.Before(from) {
			out = append(out, due)
		}
	}
	return out
}

// skip goes from a due date to one shortly before a day is reached, later (way is 1) or earlier (-1), and returns how many
// steps that are and where it is then. It takes one calculation however far the day is. Outside UTC a clock can be put
// forward on one of the days between, and two payments a month have no equal steps, so there it stays where it is.
func (r Recurring) skip(way int, due, day time.Time) (int, time.Time) {
	days, months := r.Cadence.Days(), r.Cadence.Months()
	steps := 0
	switch {
	case due.Location() != time.UTC:
	case days > 0:
		steps = way * int(day.Sub(due)/(24*time.Hour)) / days
	case months > 0:
		steps = way * (12*(day.Year()-due.Year()) + int(day.Month()) - int(due.Month())) / months
	}
	if steps -= 2; steps <= 0 {
		return 0, due
	}
	if days > 0 {
		return steps, due.AddDate(0, 0, way*steps*days)
	}
	return steps, r.step(due, time.Date(due.Year(), due.Month()+time.Month(way*steps*months), 1, 0, 0, 0, 0, time.UTC))
}

// Ended reports whether the item was cancelled before a day, so that nothing is due on it any more.
func (r Recurring) Ended(day time.Time) bool {
	return !r.CancelledOn.IsZero() && day.After(r.lastDay())
}

// lastDay is the day the item was cancelled, up to its last moment, in the time zone of NextDue.
func (r Recurring) lastDay() time.Time {
	year, month, day := r.CancelledOn.Date()
	return time.Date(year, month, day, 23, 59, 59, 0, r.NextDue.Location())
}

// Advance returns a copy with NextDue moved one cadence forward, as used after
// a due occurrence is posted.
func (r Recurring) Advance() Recurring { return r.DueOn(r.DueAfter(r.NextDue)) }

// DueOn returns a copy whose next due date is another one of its due dates. Moves of the payments before
// it are used up and dropped.
func (r Recurring) DueOn(due time.Time) Recurring {
	r.DueDay, r.NextDue = r.dayToKeep(), due
	return r.withMoves(func(move DueMove) bool { return !r.passed(move) })
}

// dayToKeep is the day of the month to remember, or 0 when every month has that day.
func (r Recurring) dayToKeep() int {
	if day := r.dayOfMonth(); r.Cadence.Months() > 0 && day > 28 {
		return day
	}
	return 0
}
