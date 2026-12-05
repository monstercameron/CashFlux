// SPDX-License-Identifier: MIT

package ledger

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// NetWorthResult is net worth with explainability: the base-currency totals plus
// any accounts that could not be converted because their currency has no exchange
// rate. The UI shows the figure AND a notice, rather than silently collapsing the
// whole total to zero (the determinism rule).
type NetWorthResult struct {
	Net               money.Money
	Assets            money.Money
	Liabilities       money.Money
	MissingCurrencies []string // sorted, unique currency codes with no rate
	ExcludedAccounts  []string // names of accounts excluded for a missing rate
	// ExcludedByChoice holds the names of accounts the household deliberately
	// flagged out of net worth (Account.ExcludeFromNetWorth, AC11), in account
	// order. The net-worth surface discloses the count so the figure is never
	// silently reduced — the same contract as ExcludedAccounts above.
	ExcludedByChoice []string
}

// NetWorthExplained is like NetWorth but never fails on a missing exchange rate:
// an account whose currency has no rate is EXCLUDED from the totals and reported
// in MissingCurrencies/ExcludedAccounts — never treated as base or zero. Other
// errors (e.g. a corrupt balance) still propagate.
func NetWorthExplained(accounts []domain.Account, all []domain.Transaction, rates currency.Rates) (NetWorthResult, error) {
	// Net worth only asks for balances of eligible accounts. Compute those in
	// one transaction pass rather than rescanning the ledger once per account.
	// Duplicate IDs cannot be represented by Balances' ID-keyed result, so keep
	// the legacy per-account path for that malformed-but-possible API input.
	eligible := make([]domain.Account, 0, len(accounts))
	seen := make(map[string]struct{}, len(accounts))
	for _, a := range accounts {
		if !a.CountsInNetWorth() {
			continue
		}
		if _, exists := seen[a.ID]; exists {
			return netWorthAccumulate(accounts, rates, func(a domain.Account) (money.Money, error) {
				return Balance(a, all)
			})
		}
		seen[a.ID] = struct{}{}
		eligible = append(eligible, a)
	}
	balances, _ := Balances(eligible, all)
	return netWorthAccumulate(accounts, rates, func(a domain.Account) (money.Money, error) {
		if bal, ok := balances[a.ID]; ok {
			return bal, nil
		}
		// Preserve Balance's specific error (including its context and wrapping)
		// for the account that failed, instead of returning a bulk-map sentinel.
		return Balance(a, all)
	})
}

// netWorthAccumulate is the explained entry to the shared accumulation core.
// balanceOf supplies eligible balances; missing-rate exclusions, checked
// liability magnitudes and net = assets − liabilities are computed once below.
func netWorthAccumulate(accounts []domain.Account, rates currency.Rates, balanceOf func(domain.Account) (money.Money, error)) (NetWorthResult, error) {
	return accumulateAccountTotals(accounts, rates, balanceOf, accountTotalsPolicy{explainMissingRates: true})
}

// Strict household totals, explained totals and explicit class values share
// conversion, liability magnitude and checked addition; only selection and the
// handling of a missing exchange rate differ.
type accountTotalsPolicy struct {
	includeChosenAccounts bool
	explainMissingRates   bool
}

// liabilityContributionChecked returns a liability account's signed contribution
// to net worth in the base currency: negative when money is owed, positive when
// the account carries a genuine credit/overpayment (#262).
func liabilityContributionChecked(a domain.Account, conv money.Money) (money.Money, error) {
	if a.InflowSign() < 0 {
		negated, err := conv.NegChecked()
		if err != nil {
			return money.Money{}, fmt.Errorf("ledger: account %s liability magnitude: %w", a.ID, err)
		}
		return negated, nil
	}
	return conv, nil
}

func accumulateAccountTotals(accounts []domain.Account, rates currency.Rates, balanceOf func(domain.Account) (money.Money, error), policy accountTotalsPolicy) (NetWorthResult, error) {
	res := NetWorthResult{Assets: money.Zero(rates.Base), Liabilities: money.Zero(rates.Base)}
	missing := map[string]bool{}
	for _, a := range accounts {
		if a.Archived {
			continue
		}
		// AC11: accounts the household flagged out of net worth are omitted from
		// the totals and disclosed by name, never silently dropped.
		if !a.CountsInNetWorth() && !policy.includeChosenAccounts {
			res.ExcludedByChoice = append(res.ExcludedByChoice, a.Name)
			continue
		}
		bal, err := balanceOf(a)
		if err != nil {
			return NetWorthResult{}, err
		}
		conv, err := rates.Convert(bal, rates.Base)
		if err != nil {
			if policy.explainMissingRates && errors.Is(err, currency.ErrUnknownRate) {
				missing[strings.ToUpper(strings.TrimSpace(a.Currency))] = true
				res.ExcludedAccounts = append(res.ExcludedAccounts, a.Name)
				continue
			}
			return NetWorthResult{}, err
		}
		if a.Class == domain.ClassLiability {
			// Preserve the signed direction of a liability balance using its fixed
			// booking convention (#262): an amount owed adds to Liabilities, while
			// a genuine credit/overpayment adds to Assets (increasing net worth).
			stated, signErr := liabilityContributionChecked(a, conv)
			if signErr != nil {
				return NetWorthResult{}, signErr
			}
			if stated.Amount < 0 {
				owed, negErr := stated.NegChecked()
				if negErr != nil {
					return NetWorthResult{}, fmt.Errorf("ledger: account %s liability magnitude: %w", a.ID, negErr)
				}
				if res.Liabilities, err = res.Liabilities.Add(owed); err != nil {
					return NetWorthResult{}, err
				}
			} else if stated.Amount > 0 {
				if res.Assets, err = res.Assets.Add(stated); err != nil {
					return NetWorthResult{}, err
				}
			}
		} else {
			if res.Assets, err = res.Assets.Add(conv); err != nil {
				return NetWorthResult{}, err
			}
		}
	}
	net, err := res.Assets.Sub(res.Liabilities)
	if err != nil {
		return NetWorthResult{}, err
	}
	res.Net = net
	for c := range missing {
		res.MissingCurrencies = append(res.MissingCurrencies, c)
	}
	sort.Strings(res.MissingCurrencies)
	return res, nil
}
