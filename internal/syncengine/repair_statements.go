// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/store"
)

func changesTouchStatements(changes []store.RecordChange) bool {
	return slices.ContainsFunc(changes, func(c store.RecordChange) bool { return c.Table == transactionTable || c.Table == accountTable })
}

// repairStatements opens every match with a statement again that one side finished and that the other side made
// untrue, by the rule that a command has on one device. It returns its changes and which statements these are.
func repairStatements(ds *store.Dataset, here, there store.Dataset) ([]store.RecordChange, []PaidTwice, error) {
	before := func(id string) []reconcile.Books { return []reconcile.Books{booksOf(&here, id), booksOf(&there, id)} }
	var broken []string
	for _, account := range ds.Accounts {
		if len(account.Reconciliations) == 0 {
			continue
		}
		now, was := booksOf(ds, account.ID), before(account.ID)
		if slices.ContainsFunc(account.Reconciliations, func(match domain.Reconciliation) bool { return reconcile.Broken(match, now, was...) }) {
			broken = append(broken, account.ID)
		}
	}
	if len(broken) == 0 {
		return nil, nil, nil
	}
	repaired, changes, err := inKernel(*ds, func(tx *kernel.Tx) error {
		for _, id := range broken {
			if err := accounts.ReopenBroken(tx, id, before(id)...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	ds.Accounts, ds.KV = repaired.Accounts, repaired.KV
	newest := maxAuditEntryTime(ds.AuditEntries)
	out, err := addRepairEntries(ds, sortedChanges(changes), func(RecordKey) time.Time { return newest })
	return out, StatementsOpenedIn(RepairsIn(out)), err
}

// booksOf is an account of a household with its entries, or nothing when it is not there.
func booksOf(ds *store.Dataset, id string) reconcile.Books {
	account, _ := domain.AccountByID(ds.Accounts, id)
	return reconcile.Books{Account: account, Rows: slices.DeleteFunc(slices.Clone(ds.Transactions), func(t domain.Transaction) bool { return t.AccountID != id })}
}

// StatementsOpenedIn finds in the entries of the history which statements repairStatements opened again, here or on
// another device. Of several of one account it names the newest, which is the one to match again.
func StatementsOpenedIn(entries []auditlog.Entry) []PaidTwice {
	var out []PaidTwice
	for _, e := range entries {
		if e.Command != repairCommand {
			continue
		}
		for _, c := range e.Changes {
			if c.Table != accountTable {
				continue
			}
			if last, opened := lastOpened(c); opened {
				out = append(out, PaidTwice{Bill: c.ID, Name: c.Name, Due: last.Through(), What: StatementOpen})
			}
		}
	}
	return inOrder(out)
}

func lastOpened(c auditlog.RecordChange) (domain.Reconciliation, bool) {
	for _, f := range c.Fields {
		var was, now []domain.Reconciliation
		if f.Key != "reconciliations" || json.Unmarshal(f.Before, &was) != nil || f.After != nil && json.Unmarshal(f.After, &now) != nil {
			continue
		}
		for _, match := range slices.Backward(was) {
			if !slices.ContainsFunc(now, match.Is) {
				return match, true
			}
		}
	}
	return domain.Reconciliation{}, false
}
