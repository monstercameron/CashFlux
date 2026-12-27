// SPDX-License-Identifier: MIT

// Package neededrates says which exchange rates a household is asked for.
package neededrates

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/notifyfeed"
)

// Of returns the currencies, sorted, without an exchange rate that a total or an alert of the whole
// household needs. Nobody is asked for the rate of a currency in which there is nothing. The alerts, the
// page of exchange rates and the assistant ask this; notifyfeed.Missing is the rule.
func Of(r kernel.Reader, now time.Time) ([]string, error) {
	household, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	rates := kernelread.Rates(household)
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	budgets, err := kernel.List(r, kernel.Budgets)
	if err != nil {
		return nil, err
	}
	// An entry has the currency of its account, so with a rate for each there is nothing to look for.
	unrated := func(code string) bool { return code != "" && !rates.Has(code) }
	if !slices.ContainsFunc(accounts, func(a domain.Account) bool { return unrated(a.Currency) }) &&
		!slices.ContainsFunc(budgets, func(b domain.Budget) bool { return unrated(b.Limit.Currency) }) {
		return nil, nil
	}
	transactions, err := kernel.List(r, kernel.Transactions)
	if err != nil {
		return nil, err
	}
	return notifyfeed.Missing(now, rates, accounts, transactions, budgets), nil
}
