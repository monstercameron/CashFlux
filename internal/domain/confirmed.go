// SPDX-License-Identifier: MIT

package domain

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
)

// ConfirmedAt returns the account with its balance confirmed at a moment, or as of a day. A loan remembers the day before
// it, but not two of them between two payment days: the first of those says the same about every due date. now is the
// kernel's clock.
func (a Account) ConfirmedAt(at, now time.Time) Account {
	if a.IsInstallment() && !a.BalanceAsOf.IsZero() {
		day := dateutil.RecordedDay(a.BalanceAsOf, now)
		if n := len(a.PastConfirmed); day.Before(dateutil.RecordedDay(at, now)) && (n == 0 || a.dueBetween(a.PastConfirmed[n-1], day)) {
			a.PastConfirmed = append(a.PastConfirmed[:n:n], day)
		}
	}
	a.BalanceAsOf = at
	return a
}

// dueBetween reports whether a payment day is on the first of two days or after it, and before the second.
func (a Account) dueBetween(from, to time.Time) bool {
	return from.Before(to) && (a.DueDayOfMonth <= 0 || !lastOnDay(a.DueDayOfMonth, to.AddDate(0, 0, -1)).Before(from))
}
