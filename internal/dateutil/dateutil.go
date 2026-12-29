// SPDX-License-Identifier: MIT

// Package dateutil provides date and period helpers for CashFlux: parsing the
// canonical date format, month/week/fiscal-month ranges, and day math. These
// drive budget periods, forecasts, and reporting.
//
// Pure Go, no platform dependencies; unit-tested on native Go.
package dateutil

import (
	"fmt"
	"strconv"
	"time"
)

// Layout is the canonical date format used throughout CashFlux (ISO 8601 date).
const Layout = "2006-01-02"

// ParseDate parses a "YYYY-MM-DD" string in UTC.
func ParseDate(s string) (time.Time, error) {
	t, err := time.Parse(Layout, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("dateutil: parse %q: %w", s, err)
	}
	return t, nil
}

// FormatDate renders a time as "YYYY-MM-DD".
func FormatDate(t time.Time) string { return t.Format(Layout) }

// CashFlux dates are timezone-free calendar dates stored at UTC midnight:
// ParseDate parses "YYYY-MM-DD" in UTC, and transaction/account dates are kept
// that way. Period boundaries must therefore also be UTC-midnight calendar
// dates, or a first-of-period transaction dated 00:00Z is dropped on any
// machine in a timezone behind UTC (the local month-start lands *after* it).
// The boundary builders below take the calendar date from t (in t's own
// location, i.e. the user's wall calendar) but emit the boundary at UTC
// midnight so it compares cleanly against stored dates (C1).

// midnight returns t's calendar day at 00:00 UTC.
func midnight(t time.Time) time.Time {
	if t.Location() == time.UTC && t.Nanosecond() == 0 && t.Unix()%86400 == 0 {
		return t.Round(0)
	}
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// DayStart returns t's calendar day at 00:00 UTC — the start-of-day boundary
// used for date-only bucketing (e.g. per-day balance series).
func DayStart(t time.Time) time.Time { return midnight(t) }

// CalendarDayUTC returns t's calendar date in t's location at UTC midnight.
// Use it for date-only period boundaries compared with stored UTC dates.
func CalendarDayUTC(t time.Time) time.Time { return midnight(t) }

// DayBegins returns the moment at which the day that many days after now begins, on the clock at now's
// place. Use it for what waits until a day. In Chile and Cuba the clocks go forward at midnight: that
// day begins at one, and time.Date answers with the hour before it, which is still the day before.
func DayBegins(now time.Time, days int) time.Time {
	y, m, d := now.Date()
	begins := time.Date(y, m, d+days, 0, 0, 0, 0, now.Location())
	for begins.Hour() > 12 {
		begins = begins.Add(30 * time.Minute)
	}
	return begins
}

// RecordedDay returns the calendar day of a record that holds either a day or a moment, as the calendar
// at now's place has it. Midnight UTC (with a zero zone offset) is a date-only day, because that is
// how days are stored; anything else—including a local timestamp that happens to fall on 00:00:00 UTC—
// is a moment, which can lie on another day here than in UTC. The zero time stays zero.
func RecordedDay(at, now time.Time) time.Time {
	if at.IsZero() {
		return time.Time{}
	}
	if _, offset := at.Zone(); offset == 0 && at.Equal(midnight(at)) {
		return midnight(at)
	}
	return midnight(at.In(now.Location()))
}

// MonthStart returns the first day of t's month at 00:00 UTC.
func MonthStart(t time.Time) time.Time {
	y, m, _ := t.Date()
	return time.Date(y, m, 1, 0, 0, 0, 0, time.UTC)
}

// MonthsBetween is how many months the month of to is after the one of from, and below zero when it is before.
func MonthsBetween(from, to time.Time) int {
	return (to.Year()-from.Year())*12 + int(to.Month()) - int(from.Month())
}

// AddMonths returns t shifted by n calendar months (n may be negative).
func AddMonths(t time.Time, n int) time.Time { return t.AddDate(0, n, 0) }

// AddMonthsClamped returns t shifted by n calendar months while keeping its
// original day when possible and clamping to the target month's last day
// otherwise. The result is calculated from t each time, so Jan 31 → Feb 28 →
// Mar 31 when callers use the same anchor with offsets 1 and 2.
func AddMonthsClamped(t time.Time, n int) time.Time {
	target := time.Date(t.Year(), t.Month()+time.Month(n), 1, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
	lastDay := time.Date(target.Year(), target.Month()+1, 0, 0, 0, 0, 0, t.Location()).Day()
	day := t.Day()
	if day > lastDay {
		day = lastDay
	}
	return time.Date(target.Year(), target.Month(), day, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
}

// MonthRange returns the half-open range [start, end) covering t's month.
func MonthRange(t time.Time) (start, end time.Time) {
	start = MonthStart(t)
	end = AddMonths(start, 1)
	return start, end
}

// WeekStart returns the start of the week (00:00) containing t, where the week
// begins on weekStart (e.g. time.Monday or time.Sunday).
func WeekStart(t time.Time, weekStart time.Weekday) time.Time {
	offset := (int(t.Weekday()) - int(weekStart) + 7) % 7
	return midnight(t).AddDate(0, 0, -offset)
}

// FiscalMonthRange returns the half-open range [start, end) for the fiscal month
// containing t, where each fiscal month begins on startDay (clamped to 1..28).
func FiscalMonthRange(t time.Time, startDay int) (start, end time.Time) {
	if startDay < 1 {
		startDay = 1
	}
	if startDay > 28 {
		startDay = 28
	}
	y, m, _ := t.Date()
	anchor := time.Date(y, m, startDay, 0, 0, 0, 0, time.UTC)
	if midnight(t).Before(anchor) {
		anchor = AddMonths(anchor, -1)
	}
	return anchor, AddMonths(anchor, 1)
}

// InRange reports whether t is within the half-open range [start, end).
func InRange(t, start, end time.Time) bool {
	return !t.Before(start) && t.Before(end)
}

// DaysBetween returns the whole-day count from a to b (b − a), ignoring time of
// day and time zones (both reduced to their calendar date).
func DaysBetween(a, b time.Time) int {
	a0 := midnight(a)
	b0 := midnight(b)
	return int(b0.Sub(a0).Hours()) / 24
}

// NextMonthlyDue returns the next occurrence of a monthly due-day on or after
// the day containing `now`, at 00:00 UTC (the canonical calendar-date basis;
// see the boundary-builder note above). The day is clamped to 28 so it stays
// valid in every month, including February.
func NextMonthlyDue(now time.Time, day int) time.Time {
	if day > 28 {
		day = 28
	}
	if day < 1 {
		day = 1
	}
	y, m, d := now.Date()
	due := time.Date(y, m, day, 0, 0, 0, 0, time.UTC)
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	if due.Before(today) {
		due = AddMonths(due, 1)
	}
	return due
}

// WallClockUTC re-expresses local calendar and clock fields in UTC. Budget
// windows are timezone-free UTC calendar bounds, so compare them with this value
// rather than converting the local instant with Time.UTC.
func WallClockUTC(now time.Time) time.Time {
	y, m, d := now.Date()
	h, min, sec := now.Clock()
	return time.Date(y, m, d, h, min, sec, now.Nanosecond(), time.UTC)
}

// DayZoneKey returns a cache key for the calendar day and timezone (zone name and UTC offset in
// seconds) of now. Use it in derived-cache keys for answers that call RecordedDay or otherwise
// depend on the clock's timezone: unlike now.Location().String(), it distinguishes DST offset
// changes under "Local" and distinct unnamed time.FixedZone offsets on the same calendar day.
func DayZoneKey(now time.Time) string {
	name, offset := now.Zone()
	return CalendarDayUTC(now).Format(time.DateOnly) + "\x00" + name + "\x00" + strconv.Itoa(offset)
}
