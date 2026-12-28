// SPDX-License-Identifier: MIT

package domain

import (
	"slices"
	"testing"
	"time"
)

// A loan remembers the days on which its balance was confirmed, one between two payment days.
func TestALoanRemembersWhenItWasConfirmed(t *testing.T) {
	day := func(month time.Month, day int) time.Time { return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC) }
	loan := Account{Type: TypeLoan, Class: ClassLiability, DueDayOfMonth: 31}
	for _, c := range []struct {
		at   time.Time
		past []time.Time
	}{
		{day(1, 10).Add(15 * time.Hour), nil},
		{day(1, 10).Add(16 * time.Hour), nil}, // the same day
		{day(1, 20), []time.Time{day(1, 10)}},
		{day(1, 31), []time.Time{day(1, 10)}}, // nothing was due between the 10th and the 20th
		{day(2, 1), []time.Time{day(1, 10)}},  // what is due on the 31st was not over on that day
		{day(2, 28), []time.Time{day(1, 10), day(2, 1)}},
		{day(3, 1), []time.Time{day(1, 10), day(2, 1)}},
		{day(3, 5), []time.Time{day(1, 10), day(2, 1), day(3, 1)}}, // February ends on the 28th
		{day(3, 2), []time.Time{day(1, 10), day(2, 1), day(3, 1)}}, // as of an earlier day
	} {
		before := slices.Clone(loan.PastConfirmed)
		next := loan.ConfirmedAt(c.at, day(3, 6))
		if !next.BalanceAsOf.Equal(c.at) || !slices.Equal(next.PastConfirmed, c.past) || !slices.Equal(loan.PastConfirmed, before) {
			t.Errorf("confirmed at %s: %v, want %v", c.at, next.PastConfirmed, c.past)
		}
		loan = next
	}
	card := Account{Type: TypeCreditCard, Class: ClassLiability, BalanceAsOf: day(1, 10)}
	if past := card.ConfirmedAt(day(3, 5), day(3, 6)).PastConfirmed; past != nil {
		t.Errorf("a card remembers %v", past)
	}
}
