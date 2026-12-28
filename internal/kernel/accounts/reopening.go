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

// reopen takes back every match with a statement that a change of transactions or of the account
// itself made untrue, whichever area made the change. The newest of them is what the person is
// asked to match again: a balance covers all entries before it, so when it is right, so are the
// earlier ones.
//
// An Undo of an older change does the same to what was matched since, and also to a match that comes back
// but no longer adds up. One that just puts back what was there before leaves it as it was.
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
	accountsBefore, accountTouched, forced, err := accountChanges(tx)
	if err != nil {
		return err
	}
	for id := range accountTouched {
		touched[id] = true
	}
	var after, before []domain.Transaction
	for _, id := range slices.Sorted(maps.Keys(touched)) {
		account, found, err := kernel.Get(tx, kernel.Accounts, id)
		if err != nil {
			return err
		}
		if !found || (!accountTouched[id] && !concerned(account, deltas)) {
			continue
		}
		if exact, err := tx.Exact(kernel.RefOf(kernel.Accounts, id), kernel.Transactions.Table()); err != nil {
			return err
		} else if exact {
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
			if tx.Undoing() && !slices.ContainsFunc(was.Reconciliations, match.Is) {
				return !reconcile.Holds(account, after, match)
			}
			return (forced[id] || !reconcile.Holds(account, after, match)) && held(was, before, match)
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
		stmt := Statement{Day: last.Through()}
		if last.StatementBalance.Currency == "" || last.StatementBalance.Currency == account.Currency {
			stmt.Balance = &last.StatementBalance
		}
		if err := nextForm(tx, &account); err != nil {
			return err
		}
		if err := keepUnfinished(tx, account, match{Statement: stmt}); err != nil {
			return err
		}
	}
	tx.Notify(NoticeReopened, account.Name, last.Through())
	return kernel.Put(tx, kernel.Accounts, account)
}

// held reports whether a match was there and true before the change.
func held(was domain.Account, before []domain.Transaction, match domain.Reconciliation) bool {
	at := slices.IndexFunc(was.Reconciliations, match.Is)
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

// accountChanges returns the accounts the command changed as they were, which accounts had a change
// that can alter a closed reconciliation (opening balance, sign, currency or kind), and which of
// those always reopen every closed reconciliation (currency or kind).
func accountChanges(tx *kernel.Tx) (before map[string]domain.Account, touched, forced map[string]bool, err error) {
	deltas, err := kernel.Deltas(tx, kernel.Accounts)
	if err != nil {
		return nil, nil, nil, err
	}
	before = make(map[string]domain.Account, len(deltas))
	touched = make(map[string]bool)
	forced = make(map[string]bool)
	for _, d := range deltas {
		if d.Before != nil {
			before[d.ID] = *d.Before
		} else {
			before[d.ID] = domain.Account{} // new, so it had no match
		}
		if d.After == nil || len(d.After.Reconciliations) == 0 {
			continue
		}
		if tx.Undoing() {
			touched[d.ID] = true // a match can come back with the account or on its own
		}
		if d.Before == nil {
			continue
		}
		switch {
		case d.Before.Currency != d.After.Currency,
			d.Before.Type != d.After.Type,
			d.Before.Class != d.After.Class:
			touched[d.ID] = true
			forced[d.ID] = true
		case d.Before.OpeningBalance != d.After.OpeningBalance,
			d.Before.LiabilitySign != d.After.LiabilitySign:
			touched[d.ID] = true
		}
	}
	return before, touched, forced, nil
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
