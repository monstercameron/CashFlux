// SPDX-License-Identifier: MIT

package reports

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/lookback"
)

const (
	// usualMonths is the time of somebody who never chose one.
	usualMonths = 12
	// mostMonths keeps a mistyped number of months from asking for the time before there was money.
	mostMonths = 1200
	yearMonths = 12
	shortDays  = 31
)

func (s Span) period() lookback.Period { return lookback.Period{From: s.From, To: s.To} }

// calendar reports whether a time is a month or a year of the calendar. One month back from today is
// the current one.
func (t Time) calendar() bool { return t.Kind == Month || t.Kind == Year || t.oneMonth() }

func (t Time) oneMonth() bool { return t.Kind == Months && t.Months == 1 }

// spanOf returns the days of a time, seen from today. first is the day of the first transaction.
func spanOf(t Time, today, first time.Time) Span {
	or := func(day, otherwise time.Time) time.Time {
		if day.IsZero() {
			return otherwise
		}
		return dateutil.CalendarDayUTC(day)
	}
	var p lookback.Period
	switch t.Kind {
	case Month:
		p = lookback.Month(or(t.From, today))
		t = Time{Kind: Month, From: p.From}
	case Year:
		p = lookback.Year(or(t.From, today).Year())
		t = Time{Kind: Year, From: p.From}
	case AllDays:
		p = lookback.Period{From: or(first, today), To: today}
		t = Time{Kind: AllDays}
	case Days:
		p = lookback.Period{From: or(t.From, or(t.To, today)), To: or(t.To, today)}
		if p.To.Before(p.From) {
			p.From, p.To = p.To, p.From
		}
		t = Time{Kind: Days, From: p.From, To: p.To}
	default:
		t = Time{Kind: Months, Months: min(max(t.Months, 1), mostMonths)}
		p = lookback.LastMonths(today, t.Months)
	}
	out := Span{Time: t, From: p.From, To: p.To}
	if p.Has(today) {
		out.To, out.Running = today, t.calendar()
	}
	out.Days = out.period().Days()
	return out
}

// comparison says what a time is compared with when nobody chose.
func (s Span) comparison(against Against) Against {
	switch against {
	case TimeBefore, YearBefore, Nothing:
		return against
	}
	if s.Time.Kind == Month || s.Time.oneMonth() || s.Time.Kind == Days && s.Days <= shortDays {
		return TimeBefore
	}
	return YearBefore
}

// before returns the time that s is compared with. A month that is over is compared with all of
// another one, and one that still runs with the days up to the same day.
func (s Span) before(against Against) Span {
	p, whole := s.period(), s.Time.calendar() && !s.Running
	switch {
	case against == YearBefore || s.Time.Kind == Year:
		p = p.MonthsBack(yearMonths, whole)
	case s.Time.calendar():
		p = p.MonthsBack(1, whole)
	default:
		p = p.DaysBefore()
	}
	out := Span{Time: Time{Kind: Days, From: p.From, To: p.To}, From: p.From, To: p.To, Running: s.Running, Days: p.Days()}
	switch {
	case s.Time.Kind == Year:
		out.Time = Time{Kind: Year, From: p.From}
	case s.Time.calendar():
		out.Time = Time{Kind: Month, From: p.From}
	}
	return out
}
