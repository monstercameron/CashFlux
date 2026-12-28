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
	if a.KnownSince.IsZero() || !a.BalanceAsOf.IsZero() && a.BalanceAsOf.Before(a.KnownSince) {
		return a.BalanceAsOf
	}
	return a.KnownSince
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
	if a.KnownSince = a.KnownFrom(); a.KnownSince.Equal(at) {
		a.KnownSince = time.Time{} // BalanceAsOf says it
	}
	a.BalanceAsOf = at
	return a
}

// dueBetween reports whether a payment day is on the first of two days or after it, and before the second.
func (a Account) dueBetween(from, to time.Time) bool {
	return from.Before(to) && (a.DueDayOfMonth <= 0 || !lastOnDay(a.DueDayOfMonth, to.AddDate(0, 0, -1)).Before(from))
}
