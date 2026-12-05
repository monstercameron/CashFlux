// SPDX-License-Identifier: MIT

package appstate

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// ClassifyTransfers writes a bulk transfer classification as ONE atomic SQLite
// commit, leaving the ledger untouched if any row fails validation or storage
// (C676). Any ungrouped classified leg with a unique, exact reciprocal leg in
// the batch or ledger is linked with a shared TransferGroupID in the same write.
//
// Returns how many rows were classified. On error that count is zero.
func (a *App) ClassifyTransfers(rows []domain.Transaction) (int, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	toWrite := txnclassify.LinkReciprocalTransferPairs(rows, a.Transactions(), a.Accounts(), id.New)
	if err := a.PutTransactionsAtomic(toWrite); err != nil {
		return 0, fmt.Errorf("classify transactions: %w", err)
	}
	return len(rows), nil
}
