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

// months returns the whole months that s is about, also when it stops at today.
func (s Span) months() lookback.Period {
	p := s.period()
	switch s.Time.Kind {
	case Year:
		return lookback.Year(p.From.Year())
	case Month, Months:
		p.To = lookback.Month(p.To).To
	}
	return p
}

// RightBefore reports whether Before ends on the day before Span begins. The same days of the month before do not.
func (p Page) RightBefore() bool {
	return p.Before != nil && p.Before.To.AddDate(0, 0, 1).Equal(p.Span.From)
}

// before returns the time that s is compared with, seen from today.
func (s Span) before(against Against, today time.Time) Span {
	p := s.months().Before(today)
	if against == YearBefore {
		p = s.period().MonthsBack(yearMonths, s.Time.calendar() && !s.Running)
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
