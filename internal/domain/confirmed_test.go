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

// How old a balance is depends on the last day on which somebody said it, and how far back the account goes on the first.
func TestAnAccountKeepsTheFirstDayItsBalanceWasKnown(t *testing.T) {
	first := time.Date(2026, 1, 10, 15, 0, 0, 0, time.UTC)
	later := func(days int) time.Time { return first.AddDate(0, 0, days) }
	fund := Account{Type: TypeInvestment, BalanceAsOf: first}
	if again := fund.ConfirmedAt(first, first); !again.KnownSince.IsZero() || !again.KnownFrom().Equal(first) {
		t.Errorf("confirmed when it was added: %v", again.KnownSince)
	}
	for _, days := range []int{30, 200, 100} {
		if fund = fund.ConfirmedAt(later(days), later(300)); !fund.KnownFrom().Equal(first) || !fund.BalanceAsOf.Equal(later(days)) {
			t.Errorf("confirmed after %d days: known from %v, last on %v", days, fund.KnownFrom(), fund.BalanceAsOf)
		}
	}
	never := Account{}
	if !never.KnownFrom().IsZero() || !never.ConfirmedAt(first, first).KnownFrom().Equal(first) {
		t.Error("a balance that nobody ever said is known from the first confirmation on")
	}
	if early := (Account{BalanceAsOf: first, KnownSince: later(5)}); !early.KnownFrom().Equal(first) || !early.ConfirmedAt(later(9), later(9)).KnownFrom().Equal(first) {
		t.Error("a balance stated for an earlier day is known from that day on")
	}
}

// Confirming a balance west of UTC at exact UTC midnight (or late evening) followed by a date-only
// update for the next calendar day must keep the first-known day on the earlier local day.
func TestConfirmedAtKeepsLocalFirstDayAcrossDateOnlyUpdate(t *testing.T) {
	edt := time.FixedZone("EDT", -4*60*60)
	// 2026-03-17 20:00:00 EDT == 2026-03-18 00:00:00 UTC (exact UTC midnight).
	atMidnightUTC := time.Date(2026, 3, 17, 20, 0, 0, 0, edt)
	// 2026-03-17 22:00:00 EDT == 2026-03-18 02:00:00 UTC.
	lateEvening := time.Date(2026, 3, 17, 22, 0, 0, 0, edt)
	mar18DateOnly := time.Date(2026, 3, 18, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, 3, 18, 12, 0, 0, 0, edt)

	for name, first := range map[string]time.Time{
		"exact UTC midnight": atMidnightUTC,
		"late evening EDT":   lateEvening,
	} {
		a := Account{Type: TypeChecking, BalanceAsOf: first}
		updated := a.ConfirmedAt(mar18DateOnly, now)
		if got := updated.KnownFrom(); got.Equal(mar18DateOnly) && got.Location() == time.UTC {
			t.Errorf("%s: ConfirmedAt(2026-03-18) moved KnownFrom to date-only 2026-03-18 (KnownSince=%v, BalanceAsOf=%v)", name, updated.KnownSince, updated.BalanceAsOf)
		}
		if updated.KnownSince.IsZero() {
			t.Errorf("%s: ConfirmedAt(2026-03-18) cleared KnownSince", name)
		}
	}
}
