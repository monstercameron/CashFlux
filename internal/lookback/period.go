// SPDX-License-Identifier: MIT

// Package lookback works out what a household spent, earned and kept in a stretch of time, how that
// compares with an earlier one, and what it is made of. What a transaction counts as is decided by
// package counted.
//
// Whatever a total is split by, the rows add up to the total, to the cent.
package lookback

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
)

// Period is a stretch of calendar days. Both the first and the last day belong to it.
type Period struct{ From, To time.Time }

// Has reports whether a day lies in p.
func (p Period) Has(day time.Time) bool {
	day = dateutil.CalendarDayUTC(day)
	return !day.Before(p.From) && !day.After(p.To)
}

// Days returns the number of days in p.
func (p Period) Days() int { return dateutil.DaysBetween(p.From, p.To) + 1 }

// Until returns the part of p that is not after day.
func (p Period) Until(day time.Time) Period {
	if day = dateutil.CalendarDayUTC(day); day.Before(p.To) {
		p.To = day
	}
	return p
}

// Month returns the calendar month of day.
func Month(day time.Time) Period { return LastMonths(day, 1) }

// LastMonths returns count calendar months. The month of day is the last of them.
func LastMonths(day time.Time, count int) Period {
	first := dateutil.MonthStart(dateutil.CalendarDayUTC(day))
	return Period{From: dateutil.AddMonths(first, 1-count), To: dateutil.AddMonths(first, 1).AddDate(0, 0, -1)}
}

// Year returns a calendar year.
func Year(year int) Period {
	return Period{From: time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC), To: time.Date(year, time.December, 31, 0, 0, 0, 0, time.UTC)}
}

// MonthsBack returns the same days count months earlier. A day that the earlier month does not have
// is its last one. When whole is set, p ends with a whole month, and so does the result: February
// is compared with all 31 days of January.
func (p Period) MonthsBack(count int, whole bool) Period {
	out := Period{From: dateutil.AddMonthsClamped(p.From, -count), To: dateutil.AddMonthsClamped(p.To, -count)}
	if whole {
		out.To = Month(out.To).To
	}
	return out
}

// DaysBefore returns the days right before p, as many as p has.
func (p Period) DaysBefore() Period {
	return Period{From: p.From.AddDate(0, 0, -p.Days()), To: p.From.AddDate(0, 0, -1)}
}

// Before returns the time that p is compared with, seen from today. This is the rule of every page.
//
// Whole months, also a quarter or a year, are compared with as many whole months before them. While
// they run, only their days up to today count, and those are compared with the same days of the
// earlier months: on March 18, March with February 1 to 18. The days of this month up to today are
// this month. Any other days are compared with as many right before them.
func (p Period) Before(today time.Time) Period {
	if month := Month(today); p == month.Until(today) {
		p = month
	}
	if p.From.Day() != 1 || p.To.AddDate(0, 0, 1).Day() != 1 {
		return p.DaysBefore()
	}
	months := (p.To.Year()-p.From.Year())*12 + int(p.To.Month()-p.From.Month()) + 1
	if p.Has(today) {
		return p.Until(today).MonthsBack(months, false)
	}
	return p.MonthsBack(months, true)
}

// Unit is the length of a step.
type Unit int

// The units.
const (
	ByDay Unit = iota
	ByMonth
	ByYear
)

const (
	mostDays   = 31
	mostMonths = 24
)

// UnitFor returns the unit that shows p in a readable number of steps: days up to a month, months
// up to two years, years above.
func UnitFor(p Period) Unit {
	months := (p.To.Year()-p.From.Year())*12 + int(p.To.Month()) - int(p.From.Month()) + 1
	switch {
	case p.Days() <= mostDays:
		return ByDay
	case months <= mostMonths:
		return ByMonth
	}
	return ByYear
}

// Step is a day, a calendar month or a calendar year, as far as it lies in a period.
type Step struct {
	Period
	// Whole reports whether all days of the day, month or year lie in the period.
	Whole bool
}

// Steps cuts p at the borders of the unit. Every day of p is in exactly one step.
func (p Period) Steps(unit Unit) []Step {
	var out []Step
	for from := p.From; !from.After(p.To); {
		all := Period{From: from, To: from}
		switch unit {
		case ByMonth:
			all = Month(from)
		case ByYear:
			all = Year(from.Year())
		}
		step := Step{Period: Period{From: from, To: all.To}.Until(p.To)}
		step.Whole = step.Period == all
		out = append(out, step)
		from = step.To.AddDate(0, 0, 1)
	}
	return out
}

// Finished reports whether a step can be compared with others: it is whole, it is over, and records
// begin no later than its first day.
func (s Step) Finished(today, first time.Time) bool {
	return s.Whole && s.To.Before(dateutil.CalendarDayUTC(today)) && !first.IsZero() && !s.From.Before(dateutil.CalendarDayUTC(first))
}
