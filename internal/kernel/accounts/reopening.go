// SPDX-License-Identifier: MIT

package accounts

import (
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// NoticeReopened says that a change opened the match with a statement again. Its arguments are the
// name of the account and the day of the newest statement it is about.
const NoticeReopened = "accounts.notice.reopened"

// reopen takes back every match with a statement that a change of transactions made untrue, whichever
// area made the change. The newest of them is what the person is asked to match again: a balance
// covers all entries before it, so when it is right, so are the earlier ones.
func reopen(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	touched := make(map[string]bool)
	for _, d := range deltas {
		for _, t := range []*domain.Transaction{d.Before, d.After} {
			if t != nil && t.Cleared {
				touched[t.AccountID] = true
			}
		}
	}
	accountsBefore, err := beforeChange(tx)
	if err != nil {
		return err
	}
	var after, before []domain.Transaction
	for _, id := range slices.Sorted(maps.Keys(touched)) {
		account, found, err := kernel.Get(tx, kernel.Accounts, id)
		if err != nil {
			return err
		}
		if !found || !concerned(account, deltas) {
			continue
		}
		if after == nil {
			if after, err = kernel.List(tx, kernel.Transactions); err != nil {
				return err
			}
			before = undone(after, deltas)
		}
		was, changed := accountsBefore[id]
		if !changed {
			was = account
		}
		if err := reopenAccount(tx, account, func(match domain.Reconciliation) bool {
			return !reconcile.Holds(account, after, match) && held(was, before, match)
		}); err != nil {
			return err
		}
	}
	return nil
}

func reopenAccount(tx *kernel.Tx, account domain.Account, untrue func(domain.Reconciliation) bool) error {
	var kept, opened []domain.Reconciliation
	for _, match := range account.Reconciliations {
		if untrue(match) {
			opened = append(opened, match)
		} else {
			kept = append(kept, match)
		}
	}
	if len(opened) == 0 {
		return nil
	}
	last := opened[len(opened)-1]
	account.Reconciliations = kept
	if _, started, err := unfinished(tx, account); err != nil {
		return err
	} else if !started {
		if err := keepUnfinished(tx, account, match{Statement: Statement{Balance: &last.StatementBalance, Day: last.Through()}}); err != nil {
			return err
		}
	}
	tx.Notify(NoticeReopened, account.Name, last.Through())
	return kernel.Put(tx, kernel.Accounts, account)
}

// held reports whether a match was there and true before the change.
func held(was domain.Account, before []domain.Transaction, match domain.Reconciliation) bool {
	at := slices.IndexFunc(was.Reconciliations, func(r domain.Reconciliation) bool {
		return r.At.Equal(match.At) && r.Through().Equal(match.Through())
	})
	return at >= 0 && reconcile.Holds(was, before, was.Reconciliations[at])
}

// concerned reports whether a change touches an entry that a match of the account covers. Most changes
// are later than the last statement, and need no further look.
func concerned(account domain.Account, deltas []kernel.Delta[domain.Transaction]) bool {
	return slices.ContainsFunc(account.Reconciliations, func(match domain.Reconciliation) bool {
		return slices.ContainsFunc(deltas, func(d kernel.Delta[domain.Transaction]) bool {
			return slices.ContainsFunc([]*domain.Transaction{d.Before, d.After}, func(t *domain.Transaction) bool {
				return t != nil && t.AccountID == account.ID && reconcile.Covers(match, *t)
			})
		})
	})
}

// beforeChange returns the accounts the command changed as they were.
func beforeChange(tx *kernel.Tx) (map[string]domain.Account, error) {
	deltas, err := kernel.Deltas(tx, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	out := make(map[string]domain.Account, len(deltas))
	for _, d := range deltas {
		if d.Before != nil {
			out[d.ID] = *d.Before
		} else {
			out[d.ID] = domain.Account{} // new, so it had no match
		}
	}
	return out, nil
}

// undone returns the rows as they were before the change.
func undone(after []domain.Transaction, deltas []kernel.Delta[domain.Transaction]) []domain.Transaction {
	changed := make(map[string]bool, len(deltas))
	out := make([]domain.Transaction, 0, len(after)+len(deltas))
	for _, d := range deltas {
		changed[d.ID] = true
		if d.Before != nil {
			out = append(out, *d.Before)
		}
	}
	for _, t := range after {
		if !changed[t.ID] {
			out = append(out, t)
		}
	}
	return out
}
