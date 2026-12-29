// SPDX-License-Identifier: MIT

package ledger

import (
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Balances computes every account's balance in ONE pass over the transactions,
// returning a map keyed by account ID. Semantically identical to calling
// Balance once per account — opening balance plus the account's transactions,
// in the account's native currency — but O(A + T) instead of O(A × T), which
// matters when a variable surface needs many balances over a large ledger.
// An account whose balance errors (corrupt opening balance, or a sum that is
// too large) is absent from the map; the first such error is returned
// alongside the map, which still holds every account that computed cleanly. A
// bad account does not remove other accounts from the result.
func Balances(accounts []domain.Account, all []domain.Transaction) (map[string]money.Money, error) {
	return bulkBalances(accounts, all, false, time.Time{})
}

// BalancesThrough is Balances restricted to transactions dated on or before
// through (by UTC calendar day) (#62).
func BalancesThrough(accounts []domain.Account, all []domain.Transaction, through time.Time) (map[string]money.Money, error) {
	return bulkBalances(accounts, all, false, through)
}

// ClearedBalances is Balances over only cleared transactions — the bulk
// counterpart of ClearedBalance.
func ClearedBalances(accounts []domain.Account, all []domain.Transaction) (map[string]money.Money, error) {
	return bulkBalances(accounts, all, true, time.Time{})
}

// ClearedBalancesThrough is ClearedBalances restricted to transactions dated on
// or before through (by UTC calendar day) (#60, #62).
func ClearedBalancesThrough(accounts []domain.Account, all []domain.Transaction, through time.Time) (map[string]money.Money, error) {
	return bulkBalances(accounts, all, true, through)
}

func bulkBalances(accounts []domain.Account, all []domain.Transaction, clearedOnly bool, through time.Time) (map[string]money.Money, error) {
	out := make(map[string]money.Money, len(accounts))
	var firstErr error
	for _, a := range accounts {
		bal, err := openingBalance(a)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		out[a.ID] = bal
	}
	hasCutoff := !through.IsZero()
	var cutoff time.Time
	if hasCutoff {
		cutoff = dateutil.CalendarDayUTC(through)
	}
	for _, t := range all {
		if clearedOnly && !t.Cleared {
			continue
		}
		if hasCutoff && dateutil.CalendarDayUTC(t.Date).After(cutoff) {
			continue
		}
		bal, ok := out[t.AccountID]
		if !ok {
			continue // unknown account, or one already dropped for an error
		}
		if !Countable(domain.Account{Currency: bal.Currency}, t.Amount) {
			continue
		}
		next, err := bal.Add(t.Amount)
		if err != nil {
			// Match Balance: once an account's sequence becomes invalid, no later
			// transaction can make its final balance trustworthy again.
			delete(out, t.AccountID)
			if firstErr == nil {
				firstErr = fmt.Errorf("ledger: account %s: %w", t.AccountID, err)
			}
			continue
		}
		out[t.AccountID] = next
	}
	return out, firstErr
}

// NetWorthFromBalances is NetWorthExplained over precomputed balances (from
// Balances), so a caller that already paid for the single-pass map doesn't
// re-scan the ledger. Same contract: a missing exchange rate excludes the
// account gracefully; any other problem (here: an account absent from the map,
// i.e. its balance errored) fails the result.
func NetWorthFromBalances(accounts []domain.Account, balances map[string]money.Money, rates currency.Rates) (NetWorthResult, error) {
	return netWorthAccumulate(accounts, rates, func(a domain.Account) (money.Money, error) {
		bal, ok := balances[a.ID]
		if !ok {
			return money.Money{}, fmt.Errorf("ledger: account %s: no computed balance", a.ID)
		}
		return bal, nil
	})
}

// LiquidFromBalances is LiquidBalance over precomputed balances (from
// Balances): spendable cash across non-archived cash-type accounts, converted
// to base. Errors mirror LiquidBalance's — a cash account whose balance is
// unavailable or unconvertible fails the total.
func LiquidFromBalances(accounts []domain.Account, balances map[string]money.Money, rates currency.Rates) (money.Money, error) {
	total := money.Zero(rates.Base)
	for _, a := range accounts {
		if a.Archived {
			continue
		}
		switch a.Type {
		case domain.TypeChecking, domain.TypeDebit, domain.TypeSavings, domain.TypeCash:
		default:
			continue
		}
		bal, ok := balances[a.ID]
		if !ok {
			return money.Money{}, fmt.Errorf("ledger: account %s: no computed balance", a.ID)
		}
		conv, err := rates.Convert(bal, rates.Base)
		if err != nil {
			return money.Money{}, err
		}
		if total, err = total.Add(conv); err != nil {
			return money.Money{}, err
		}
	}
	return total, nil
}

// Begins returns the day the household's records about these accounts begin, on the calendar at now's
// place, and today when there are none. No page says anything about a day before it: balances can be
// worked out for those days too, but nobody knows whether they are right.
func Begins(accounts []domain.Account, all []domain.Transaction, now time.Time) time.Time {
	dated := slices.Clone(accounts)
	for i := range dated {
		first := dateutil.RecordedDay(dated[i].BalanceAsOf, now)
		if since := dateutil.RecordedDay(dated[i].KnownSince, now); !since.IsZero() && (first.IsZero() || since.Before(first)) {
			first = since
		}
		dated[i].BalanceAsOf, dated[i].KnownSince = first, time.Time{}
	}
	today := dateutil.CalendarDayUTC(now)
	if first, ok := FirstDay(dated, all); ok && first.Before(today) {
		return first
	}
	return today
}

// FirstDay returns the day of the first record about these accounts: a transaction, or the first balance
// somebody stated. Confirming a balance later does not move it.
func FirstDay(accounts []domain.Account, all []domain.Transaction) (time.Time, bool) {
	var first time.Time
	earlier := func(day time.Time) {
		if day = dateutil.CalendarDayUTC(day); !day.IsZero() && !dateutil.Mistyped(day) && (first.IsZero() || day.Before(first)) {
			first = day
		}
	}
	known := make(map[string]bool, len(accounts))
	for _, account := range accounts {
		known[account.ID] = true
		if since := account.KnownFrom(); !since.IsZero() {
			earlier(since)
		}
	}
	for i := range all {
		if known[all[i].AccountID] && !all[i].Date.IsZero() {
			earlier(all[i].Date)
		}
	}
	return first, !first.IsZero()
}
