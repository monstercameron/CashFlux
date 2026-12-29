// SPDX-License-Identifier: MIT

package reconcile

import (
	"math/big"
	"slices"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
)

// Holds reports whether a finished match is still true: the entries of the account that were ticked at
// the time, up to the day of the statement, add up to its balance and the difference that was accepted.
//
// An entry that was ticked after the match belongs to a later statement, even when its day is earlier:
// a check is written in one month and cashed in the next. Entries from before the app noted when they
// were ticked do not say so. That is why a match also holds when all that are ticked by now add up.
//
// Rows of other accounts are ignored, and so are those in another currency, which no balance counts.
func Holds(account domain.Account, rows []domain.Transaction, match domain.Reconciliation) bool {
	if match.StatementBalance.Currency != "" && match.StatementBalance.Currency != account.Currency {
		return false
	}
	then, now := big.NewInt(account.OpeningBalance.Amount), big.NewInt(account.OpeningBalance.Amount)
	for _, t := range rows {
		if t.AccountID != account.ID || !Covers(match, t) || !ledger.Countable(account, t.Amount) {
			continue
		}
		amount := big.NewInt(t.Amount.Amount)
		now.Add(now, amount)
		if !t.ClearedAt.After(match.At) {
			then.Add(then, amount)
		}
	}
	matched := new(big.Int).Sub(big.NewInt(match.StatementBalance.Amount), big.NewInt(match.DifferenceMinor))
	if account.InflowSign() < 0 {
		matched.Neg(matched)
	}
	return then.Cmp(matched) == 0 || now.Cmp(matched) == 0
}

// Books are an account and the entries as they were at one moment.
type Books struct {
	Account domain.Account
	Rows    []domain.Transaction
}

// Broken reports whether a finished match is not true any more because of a change: it was there and true in one
// of the books before. A command has one of these, and a sync one for each side, for each of them can have
// matched the statement without knowing what the other one changed. An account that counts in another
// currency, or that is of another kind, has no match any more, whatever its entries add up to.
func Broken(match domain.Reconciliation, now Books, before ...Books) bool {
	holds := Holds(now.Account, now.Rows, match)
	return slices.ContainsFunc(before, func(was Books) bool {
		a, b := was.Account, now.Account
		if holds && a.Currency == b.Currency && a.Type == b.Type && a.Class == b.Class {
			return false
		}
		at := slices.IndexFunc(a.Reconciliations, match.Is)
		return at >= 0 && Holds(a, was.Rows, a.Reconciliations[at])
	})
}

// Covers reports whether an entry can be part of a match: it is ticked, not later than the statement,
// and no balance correction.
func Covers(match domain.Reconciliation, t domain.Transaction) bool {
	return t.Cleared && !t.IsBalanceCheckpoint() &&
		!dateutil.CalendarDayUTC(t.Date).After(dateutil.CalendarDayUTC(match.Through()))
}
