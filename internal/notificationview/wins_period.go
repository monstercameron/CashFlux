// SPDX-License-Identifier: MIT

package notificationview

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// keptMonthlyBudgetWins counts the monthly budgets that something was spent from in the completed month
// from start to end, and not more than their limit. It judges them as the Budgets page does: with the
// limit of that month, the categories below, bills paid by transfer, and what it put aside for later bills.
func keptMonthlyBudgetWins(budgets []domain.Budget, in budgeting.ViewInput, start, end time.Time) int {
	if !slices.ContainsFunc(budgets, func(b domain.Budget) bool { return b.Period == domain.PeriodMonthly }) {
		return 0
	}
	// The budgets share this month, so its transactions are picked out once.
	in.PeriodIndex = budgeting.BuildPeriodIndex(*in.Ledger, []budgeting.PeriodSpan{{Start: start, End: end}})
	kept := 0
	for _, budget := range budgets {
		if budget.Period != domain.PeriodMonthly {
			continue
		}
		own, begun := in, false
		if own.Period, begun = in.Period.For(budget, end); !begun {
			continue
		}
		view := budgeting.EvaluateViewBudget(budget, own)
		status := view.Status.Stands()
		if view.Valid && status.Spent.IsPositive() && status.Spent.Amount <= status.Limit.Amount {
			kept++
		}
	}
	return kept
}
