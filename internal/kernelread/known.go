// SPDX-License-Identifier: MIT

package kernelread

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Accounts returns every account with the first day on which somebody said what was in it. Read them here
// wherever a page says how something developed.
func Accounts(r kernel.Reader) ([]domain.Account, error) {
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	return accounts, findKnownSince(r, accounts)
}

// KnownSince is Accounts for one that was already read.
func KnownSince(r kernel.Reader, account domain.Account) (domain.Account, error) {
	one := []domain.Account{account}
	err := findKnownSince(r, one)
	return one[0], err
}

// findKnownSince fills in the first day for accounts that lost it: earlier versions put the day of every confirmation
// in its place. The balance history proves it, back to where the opening balance was another one, and so do the days on
// which a loan was confirmed. The day found is never later than the one on the account. It is saved with the next
// confirmation and not by itself: a record that changed without a command cannot be taken back any more.
func findKnownSince(r kernel.Reader, accounts []domain.Account) error {
	points, err := kernel.List(r, kernel.BalanceSnapshots) // always, so that what is kept names it (kernel.Cached)
	if err != nil {
		return err
	}
	lost := make(map[string]*domain.Account)
	for i := range accounts {
		if a := &accounts[i]; a.KnownSince.IsZero() && !a.BalanceAsOf.IsZero() {
			lost[a.ID] = a
		}
	}
	other := make(map[string]time.Time) // the last day on which the opening balance was another one
	for _, p := range points {
		if a := lost[p.AccountID]; a != nil && p.BalanceMinor != a.OpeningBalance.Amount && p.AsOf.After(other[a.ID]) {
			other[a.ID] = p.AsOf
		}
	}
	earlier := func(a *domain.Account, day time.Time) {
		if !day.IsZero() && day.Before(a.KnownFrom()) {
			a.KnownSince = day
		}
	}
	for _, p := range points {
		if a := lost[p.AccountID]; a != nil && p.BalanceMinor == a.OpeningBalance.Amount && !p.AsOf.Before(other[a.ID]) {
			earlier(a, p.AsOf)
		}
	}
	for _, a := range lost {
		if len(a.PastConfirmed) > 0 {
			earlier(a, slices.MinFunc(a.PastConfirmed, time.Time.Compare))
		}
	}
	return nil
}
