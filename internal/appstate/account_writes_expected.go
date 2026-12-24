// SPDX-License-Identifier: MIT

package appstate

import (
	"encoding/json"
	"sort"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func accountTransactions(rows []domain.Transaction, accountID string) []domain.Transaction {
	out := make([]domain.Transaction, 0)
	for _, row := range rows {
		if row.AccountID == accountID {
			out = append(out, row)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func cloneTransactions(rows []domain.Transaction) []domain.Transaction {
	out, _ := cloneTransactionsChecked(rows)
	return out
}

func cloneTransactionsChecked(rows []domain.Transaction) ([]domain.Transaction, error) {
	encoded, err := json.Marshal(rows)
	if err != nil {
		return nil, err
	}
	var out []domain.Transaction
	if err := json.Unmarshal(encoded, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func sameTransactionSet(a, b []domain.Transaction) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || !sameTransaction(a[i], b[i]) {
			return false
		}
	}
	return true
}

func sameJSON(a, b any) bool {
	left, err1 := json.Marshal(a)
	right, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && string(left) == string(right)
}
