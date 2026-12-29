// SPDX-License-Identifier: MIT

package domain

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
)

// KnownFrom returns the first day, or moment, on which somebody said what was in the account. BalanceAsOf is the last
// one: how old a balance is depends on it, but not how far back the past of the account goes. It is zero when nobody
// ever said.
func (a Account) KnownFrom() time.Time {
	if a.KnownSince.IsZero() {
		return a.BalanceAsOf
	}
	if a.BalanceAsOf.IsZero() {
		return a.KnownSince
	}
	if earlierRecorded(a.BalanceAsOf, a.KnownSince) {
		return a.BalanceAsOf
	}
	return a.KnownSince
}

// isDateOnly reports whether t is a date-only calendar day stored at 00:00:00 UTC with zero zone offset.
func isDateOnly(t time.Time) bool {
	_, offset := t.Zone()
	return offset == 0 && t.Equal(dateutil.CalendarDayUTC(t))
}

// earlierRecorded reports whether a represents an earlier day or moment than b. When one is a
// date-only UTC midnight and the other carries a non-UTC offset, compare their calendar days so a
// late-evening local confirmation west of UTC is not misordered after the next date-only day.
func earlierRecorded(a, b time.Time) bool {
	if isDateOnly(a) != isDateOnly(b) {
		_, offA := a.Zone()
		_, offB := b.Zone()
		if offA != 0 || offB != 0 {
			return dateutil.CalendarDayUTC(a).Before(dateutil.CalendarDayUTC(b))
		}
	}
	return a.Before(b)
}

// ConfirmedAt returns the account with its balance confirmed at a moment, or as of a day. It keeps the first day on which
// the balance was known, so that confirming it rewrites no past. A loan remembers the day before it too, but not two of them between two payment days: the first of those says the same about every due date. now is the
// kernel's clock.
func (a Account) ConfirmedAt(at, now time.Time) Account {
	if a.IsInstallment() && !a.BalanceAsOf.IsZero() {
		day := dateutil.RecordedDay(a.BalanceAsOf, now)
		if n := len(a.PastConfirmed); day.Before(dateutil.RecordedDay(at, now)) && (n == 0 || a.dueBetween(a.PastConfirmed[n-1], day)) {
			a.PastConfirmed = append(a.PastConfirmed[:n:n], day)
		}
	}
	first := a.KnownFrom()
	if !a.KnownSince.IsZero() && !a.BalanceAsOf.IsZero() {
		if dateutil.RecordedDay(a.BalanceAsOf, now).Before(dateutil.RecordedDay(a.KnownSince, now)) {
			first = a.BalanceAsOf
		} else {
			first = a.KnownSince
		}
	}
	if a.KnownSince = first; a.KnownSince.Equal(at) && dateutil.RecordedDay(a.KnownSince, now).Equal(dateutil.RecordedDay(at, now)) {
		a.KnownSince = time.Time{} // BalanceAsOf says it
	}
	a.BalanceAsOf = at
	return a
}

// dueBetween reports whether a payment day is on the first of two days or after it, and before the second.
func (a Account) dueBetween(from, to time.Time) bool {
	return from.Before(to) && (a.DueDayOfMonth <= 0 || !lastOnDay(a.DueDayOfMonth, to.AddDate(0, 0, -1)).Before(from))
}
