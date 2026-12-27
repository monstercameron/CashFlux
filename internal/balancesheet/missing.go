// SPDX-License-Identifier: MIT

package balancesheet

import (
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Missing names the currencies of counting accounts whose balance today cannot be converted to the
// base currency, split by the side of the balance sheet they stand on. An account with a zero
// balance is skipped because zero in any currency is zero in the base currency; an archived or
// excluded account is skipped because it is not on the balance sheet.
type Missing struct {
	Own []string
	Owe []string
	Net []string
}

// MissingFrom works out which missing exchange rates affect each side of the balance sheet given
// precomputed stored balances. Accounts absent from balances are skipped.
func MissingFrom(accounts []domain.Account, balances map[string]money.Money, rates currency.Rates) (Missing, error) {
	var own, owe, net map[string]bool
	add := func(m *map[string]bool, cur string) {
		if *m == nil {
			*m = map[string]bool{}
		}
		(*m)[cur] = true
	}
	for _, account := range accounts {
		if !account.CountsInNetWorth() || rates.Has(account.Currency) {
			continue
		}
		bal, ok := balances[account.ID]
		if !ok {
			continue
		}
		stated, err := bal.Mul(account.InflowSign())
		if err != nil {
			return Missing{}, err
		}
		if stated.IsZero() {
			continue
		}
		if owned, _ := SideOf(account, stated.Amount); owned {
			add(&own, account.Currency)
		} else {
			add(&owe, account.Currency)
		}
		add(&net, account.Currency)
	}
	return Missing{Own: sortedCodes(own), Owe: sortedCodes(owe), Net: sortedCodes(net)}, nil
}

// MissingThrough works out which missing exchange rates affect each side of the balance sheet at
// the end of today. When every counting account has a rate, it returns immediately without scanning
// transactions.
func MissingThrough(accounts []domain.Account, txns []domain.Transaction, today time.Time, rates currency.Rates) (Missing, error) {
	var unrated []domain.Account
	for _, account := range accounts {
		if account.CountsInNetWorth() && !rates.Has(account.Currency) {
			unrated = append(unrated, account)
		}
	}
	if len(unrated) == 0 {
		return Missing{}, nil
	}
	balances, err := ledger.BalancesThrough(unrated, txns, today)
	if err != nil {
		return Missing{}, err
	}
	return MissingFrom(unrated, balances, rates)
}

func sortedCodes(m map[string]bool) []string {
	if len(m) == 0 {
		return nil
	}
	return slices.Sorted(maps.Keys(m))
}
