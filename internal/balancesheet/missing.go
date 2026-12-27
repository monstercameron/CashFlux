// SPDX-License-Identifier: MIT

package balancesheet

import (
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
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
	// Accounts are the ids of the accounts that are left out for want of a rate, in the order they were given.
	Accounts []string
}

// MissingFrom works out which missing exchange rates affect each side of the balance sheet given
// precomputed stored balances. Accounts absent from balances are skipped.
func MissingFrom(accounts []domain.Account, balances map[string]money.Money, rates currency.Rates) (Missing, error) {
	var own, owe, net map[string]bool
	var without []string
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
		without = append(without, account.ID)
	}
	return Missing{Own: sortedCodes(own), Owe: sortedCodes(owe), Net: sortedCodes(net), Accounts: without}, nil
}

// MissingThrough works out which missing exchange rates affect each side of the balance sheet at
// the end of today. When every counting account has a rate, it returns immediately without scanning
// transactions.
func MissingThrough(accounts []domain.Account, txns []domain.Transaction, today time.Time, rates currency.Rates) (Missing, error) {
	unrated := withoutRate(accounts, rates)
	if len(unrated) == 0 {
		return Missing{}, nil
	}
	return missingOn(unrated, txns, today, rates)
}

// MissingOver is MissingThrough for the cutoffs of a Series: it names every currency in which there was
// money at one of them.
func MissingOver(accounts []domain.Account, txns []domain.Transaction, cutoffs []time.Time, rates currency.Rates) (Missing, error) {
	unrated := withoutRate(accounts, rates)
	if len(unrated) == 0 {
		return Missing{}, nil
	}
	own := bookedOn(unrated, txns)
	var out Missing
	seen := map[string]bool{}
	for _, cutoff := range cutoffs {
		at, err := missingOn(unrated, own, cutoff.AddDate(0, 0, -1), rates)
		if err != nil {
			return Missing{}, err
		}
		out.Own, out.Owe, out.Net = together(out.Own, at.Own), together(out.Owe, at.Owe), together(out.Net, at.Net)
		for _, id := range at.Accounts {
			seen[id] = true
		}
	}
	for _, account := range unrated {
		if seen[account.ID] {
			out.Accounts = append(out.Accounts, account.ID)
		}
	}
	return out, nil
}

// MissingDuring names the currencies, sorted, without a rate in which there was money at any moment from the
// beginning of one day to the end of another. That is so when there was some at the beginning, or when
// anything moved since.
func MissingDuring(accounts []domain.Account, txns []domain.Transaction, from, to time.Time, rates currency.Rates) ([]string, error) {
	unrated := withoutRate(accounts, rates)
	if len(unrated) == 0 {
		return nil, nil
	}
	own := bookedOn(unrated, txns)
	before, err := missingOn(unrated, own, from.AddDate(0, 0, -1), rates)
	if err != nil {
		return nil, err
	}
	moved := map[string]bool{}
	first, last := dateutil.CalendarDayUTC(from), dateutil.CalendarDayUTC(to)
	for i := range own {
		if day := dateutil.CalendarDayUTC(own[i].Date); !own[i].Amount.IsZero() && !day.Before(first) && !day.After(last) {
			moved[own[i].Amount.Currency] = true
		}
	}
	return together(before.Net, sortedCodes(moved)), nil
}

func withoutRate(accounts []domain.Account, rates currency.Rates) []domain.Account {
	var out []domain.Account
	for _, account := range accounts {
		if account.CountsInNetWorth() && !rates.Has(account.Currency) {
			out = append(out, account)
		}
	}
	return out
}

// missingOn is MissingThrough for accounts that count and have no rate.
func missingOn(unrated []domain.Account, txns []domain.Transaction, day time.Time, rates currency.Rates) (Missing, error) {
	balances, err := ledger.BalancesThrough(unrated, txns, day)
	if err != nil {
		return Missing{}, err
	}
	return MissingFrom(unrated, balances, rates)
}

func bookedOn(accounts []domain.Account, txns []domain.Transaction) []domain.Transaction {
	ids := make(map[string]bool, len(accounts))
	for _, account := range accounts {
		ids[account.ID] = true
	}
	var out []domain.Transaction
	for i := range txns {
		if ids[txns[i].AccountID] {
			out = append(out, txns[i])
		}
	}
	return out
}

func together(a, b []string) []string {
	return slices.Compact(slices.Sorted(slices.Values(slices.Concat(a, b))))
}

func sortedCodes(m map[string]bool) []string {
	if len(m) == 0 {
		return nil
	}
	return slices.Sorted(maps.Keys(m))
}
