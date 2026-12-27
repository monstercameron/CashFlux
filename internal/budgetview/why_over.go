// SPDX-License-Identifier: MIT

package budgetview

import (
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/whyover"
)

// ExplainOver finds the main reason a budget went over, or will at its pace. The top shop's amount
// and the number of payments are those behind the status; the previous ones describe the period
// before it.
func ExplainOver(status budgeting.Status, topShop int64, count int, previousSpent int64, previousCount int) (whyover.Result, bool) {
	return whyover.Explain(whyover.Input{
		LimitMinor:          status.Limit.Amount,
		SpentMinor:          status.Spent.Amount,
		PaidByTransferMinor: status.Committed.PaidByTransfer.Amount,
		TopDriverMinor:      topShop,
		Count:               count,
		PriorSpentMinor:     previousSpent,
		PriorCount:          previousCount,
		ElapsedBP:           int(status.Projection.Elapsed * 10000), // a share of the period, not money
		ProjectedMinor:      status.Projection.Projected.Amount,
	})
}
