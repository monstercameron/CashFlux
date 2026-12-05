// SPDX-License-Identifier: MIT

package txncalendarview

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnfilter"
)

func TestScopeSplitTransactionsForCategory139(t *testing.T) {
	tx := domain.Transaction{
		ID:     "t1",
		Date:   time.Date(2026, 7, 3, 0, 0, 0, 0, time.UTC),
		Amount: money.New(-21400, "USD"),
		Splits: []domain.CategorySplit{
			{CategoryID: "dining", Amount: money.New(-2000, "USD")},
			{CategoryID: "groceries", Amount: money.New(-19400, "USD")},
		},
	}
	scoped := scopeSplitTransactionsForCategory([]domain.Transaction{tx}, txnfilter.Criteria{Category: "dining"})
	if len(scoped) != 1 || scoped[0].Amount.Amount != -2000 {
		t.Fatalf("scoped split amount = %d, want -2000", scoped[0].Amount.Amount)
	}
	// Original transaction must remain untouched at -21400.
	if tx.Amount.Amount != -21400 {
		t.Fatalf("original mutated: %d", tx.Amount.Amount)
	}
}
