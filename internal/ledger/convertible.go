// SPDX-License-Identifier: MIT

package ledger

import (
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// Convertible returns the accounts that count in net worth and have an exchange rate, and the
// currencies, sorted, of those that count but have none.
func Convertible(accounts []domain.Account, rates currency.Rates) ([]domain.Account, []string) {
	kept := make([]domain.Account, 0, len(accounts))
	missing := map[string]bool{}
	for _, account := range accounts {
		switch {
		case !account.CountsInNetWorth():
		case rates.Has(account.Currency):
			kept = append(kept, account)
		default:
			missing[account.Currency] = true
		}
	}
	return kept, slices.Sorted(maps.Keys(missing))
}

// ConvertibleBetween returns the transactions dated in [start, end) that have an exchange rate, and
// the currencies, sorted, of income and spending in that time that have none.
func ConvertibleBetween(transactions []domain.Transaction, rates currency.Rates, start, end time.Time) ([]domain.Transaction, []string) {
	n := 0
	for i := range transactions {
		date := transactions[i].Date
		if !date.Before(start) && date.Before(end) && rates.Has(transactions[i].Amount.Currency) {
			n++
		}
	}
	var kept []domain.Transaction
	if n > 0 {
		kept = make([]domain.Transaction, 0, n)
	}
	var missing map[string]bool
	for i := range transactions {
		date := transactions[i].Date
		if date.Before(start) || !date.Before(end) {
			continue
		}
		if rates.Has(transactions[i].Amount.Currency) {
			kept = append(kept, transactions[i])
		} else if !transactions[i].IsTransfer() && transactions[i].CountsInReports() && !transactions[i].Amount.IsZero() {
			if missing == nil {
				missing = map[string]bool{}
			}
			missing[transactions[i].Amount.Currency] = true
		}
	}
	if len(missing) == 0 {
		return kept, nil
	}
	return kept, slices.Sorted(maps.Keys(missing))
}
