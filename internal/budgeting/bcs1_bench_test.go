// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func bcs1Fixture() ([]domain.Budget, []domain.Category, []domain.Transaction, []domain.TxnLink) {
	budgets := make([]domain.Budget, 25)
	cats := make([]domain.Category, 25)
	for i := range budgets {
		id := fmt.Sprint(i)
		cats[i] = domain.Category{ID: id, Name: "Category " + id, Kind: domain.KindExpense}
		budgets[i] = domain.Budget{ID: id, CategoryID: id, Period: domain.PeriodMonthly, Limit: usd(100000)}
	}
	txns := make([]domain.Transaction, 50000)
	for i := range txns {
		txns[i] = domain.Transaction{ID: fmt.Sprint(i), CategoryID: fmt.Sprint(i % 25), Date: time.Date(2026, time.Month(i%12+1), 10, 0, 0, 0, 0, time.UTC), Amount: usd(-100)}
	}
	txns[1].Amount = usd(60)
	links := []domain.TxnLink{{ID: "refund", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"0", "1"}, Amount: usd(60)}}
	return budgets, cats, txns, links
}
