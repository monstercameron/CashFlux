// SPDX-License-Identifier: MIT

package budgetview

import (
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/whyover"
)

// ExplainOver finds the main reason a budget went over, or will at its pace. The top shop's amount
// and the number of payments are those behind the status; the previous ones describe the period
// before it. What was put aside for later bills is gone like a bill that was paid by transfer.
func ExplainOver(status budgeting.Status, topShop int64, count int, previousSpent int64, previousCount int) (whyover.Result, bool) {
	besides := status.Committed.PaidByTransfer.Amount
	if sum, err := money.Add(besides, status.Committed.SetAside.Amount); err == nil {
		besides = sum
	}
	return whyover.Explain(whyover.Input{
		LimitMinor:          status.Limit.Amount,
		SpentMinor:          status.Spent.Amount,
		PaidByTransferMinor: besides,
		TopDriverMinor:      topShop,
		Count:               count,
		PriorSpentMinor:     previousSpent,
		PriorCount:          previousCount,
		ElapsedBP:           int(status.Projection.Elapsed * 10000), // a share of the period, not money
		ProjectedMinor:      status.Projection.Projected.Amount,
	})
}
