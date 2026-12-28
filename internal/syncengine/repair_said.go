// SPDX-License-Identifier: MIT

package syncengine

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/debtsign"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/provisional"
	"github.com/monstercameron/CashFlux/internal/store"
)

// repairSaid makes the balance corrections of accounts fit what was said about their balances once the entries of both
// sides are together, by the rule of provisional.Hold, as internal/kernel/accounts does for a command: each side made
// them smaller by its own entries only.
func repairSaid(ds *store.Dataset, here, there store.Dataset) ([]store.RecordChange, error) {
	corrected := map[string]bool{}
	for _, t := range ds.Transactions {
		if t.IsBalanceCheckpoint() {
			corrected[t.AccountID] = true
		}
	}
	var out []store.RecordChange
	for _, account := range ds.Accounts {
		if len(account.SaidBalances) == 0 && !corrected[account.ID] {
			continue
		}
		said, err := saidOnEither(account, ds.Transactions, []store.Dataset{here, there})
		if err != nil {
			return nil, err
		}
		changes, err := provisional.Hold(account, said, ds.Transactions)
		if err != nil {
			return nil, fmt.Errorf("syncengine: %w", err)
		}
		for _, c := range changes {
			change, err := saveCorrection(ds, account, c)
			if err != nil {
				return nil, err
			}
			out = append(out, change)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	newest := maxAuditEntryTime(ds.AuditEntries)
	return addRepairs(ds, sortedChanges(out), func(RecordKey) time.Time { return newest }, true)
}

// saidOnEither returns what was said about the balance of an account. Of a correction of an earlier version the account
// knows nothing. When both sides entered something, each kept the balance of its day by itself, so the first one that
// has the correction says what it was. When one of them has everything, the books are as that one kept them.
func saidOnEither(account domain.Account, rows []domain.Transaction, sides []store.Dataset) ([]domain.SaidBalance, error) {
	out := account.SaidBalances
	unknown := slices.DeleteFunc(provisional.Of(account.ID, rows), func(t domain.Transaction) bool {
		_, named := provisional.On(out, t.Date)
		return named
	})
	if len(unknown) == 0 || slices.ContainsFunc(sides, func(side store.Dataset) bool { return sameEntries(account.ID, side.Transactions, rows) }) {
		return out, nil
	}
	for _, side := range sides {
		was, there := domain.AccountByID(side.Accounts, account.ID)
		if !there {
			continue
		}
		days, err := provisional.Days(was, side.Transactions)
		if err != nil {
			return nil, fmt.Errorf("syncengine: what was said about account %s: %w", account.ID, err)
		}
		for _, row := range unknown {
			said, there := provisional.On(days, row.Date)
			if _, named := provisional.On(out, row.Date); there && !named {
				out = provisional.With(out, said)
			}
		}
	}
	return out, nil
}

// sameEntries reports whether two lists of transactions give an account the same balance on every day.
func sameEntries(accountID string, a, b []domain.Transaction) bool {
	type entry struct {
		day    time.Time
		amount money.Money
	}
	of := func(rows []domain.Transaction) map[string]entry {
		out := map[string]entry{}
		for _, t := range rows {
			if t.AccountID == accountID {
				out[t.ID] = entry{t.Date, t.Amount}
			}
		}
		return out
	}
	return maps.Equal(of(a), of(b))
}

func saveCorrection(ds *store.Dataset, account domain.Account, c provisional.Correction) (store.RecordChange, error) {
	var before, after any
	id := ""
	if c.Before != nil {
		id, before = c.Before.ID, *c.Before
	}
	if c.After != nil {
		id, after = c.After.ID, debtsign.Mark(*c.After, c.Before, account)
	}
	change, err := changeOf(transactionTable, id, before, after)
	if err != nil {
		return change, err
	}
	return change, putRecord(ds, RecordKey{Table: transactionTable, ID: id}, change.After)
}
