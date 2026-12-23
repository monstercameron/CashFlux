// SPDX-License-Identifier: MIT

package store

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/debtsign"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// markEntries notes on transactions that are about to be saved on a converted debt that they have its
// one sign (#530). The kernel does this in a reaction; this is for the code that still saves by
// itself. An entry that leaves a converted debt is marked anew too. What a sync or a saved file brings
// in is not marked, since it may be from before.
func (s *SQLiteStore) markEntries(txns ...domain.Transaction) ([]domain.Transaction, error) {
	converted, err := s.convertedDebts()
	if err != nil || len(converted) == 0 {
		return txns, err
	}
	out := make([]domain.Transaction, len(txns))
	for i, t := range txns {
		out[i] = t
		account, ok := converted[t.AccountID]
		if !ok && !t.DebtMark.Of(t.ID) {
			continue
		}
		var saved *domain.Transaction
		if row, found, err := s.GetTransaction(t.ID); err != nil {
			return nil, fmt.Errorf("store: read transaction %s: %w", t.ID, err)
		} else if found {
			saved = &row
		}
		out[i] = debtsign.Mark(t, saved, account)
	}
	return out, nil
}

func (s *SQLiteStore) convertedDebts() (map[string]domain.Account, error) {
	accounts, err := queryRows[domain.Account](s.db, "SELECT data FROM accounts WHERE json_extract(data, '$.debtRepair') IS NOT NULL")
	if err != nil {
		return nil, fmt.Errorf("store: read converted debts: %w", err)
	}
	out := make(map[string]domain.Account, len(accounts))
	for _, account := range accounts {
		out[account.ID] = account
	}
	return out, nil
}

// MarkEntry is the mark for a transaction that is written with ReplayChangesExpected.
func (s *SQLiteStore) MarkEntry(t domain.Transaction) (domain.Transaction, error) {
	marked, err := s.markEntries(t)
	if err != nil {
		return t, err
	}
	return marked[0], nil
}
