// SPDX-License-Identifier: MIT

package notificationview

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// keptMonthlyBudgetWins counts the monthly budgets kept in the completed month from start to end:
// a spending budget with positive spend at or below its limit, or a saving budget whose target was
// reached. It judges them as the Budgets page does: with the limit of that month, the categories
// below, bills paid by transfer, and what it put aside for later bills.
func keptMonthlyBudgetWins(budgets []domain.Budget, in budgeting.ViewInput, start, end time.Time) int {
	if everyday, ok := in.EverydayBudget(); ok && everyday.Valid && len(everyday.NoRate) == 0 && budgetKept(everyday.Budget, everyday.Status) {
		return 1
	}
	budgets = budgeting.OneByOne(budgets, in.HouseholdMethod)
	if !slices.ContainsFunc(budgets, func(b domain.Budget) bool { return budgeting.MonthlyIn(b, start) }) {
		return 0
	}
	// The budgets share this month, so its transactions are picked out once.
	in.PeriodIndex = budgeting.BuildPeriodIndex(*in.Ledger, []budgeting.PeriodSpan{{Start: start, End: end}})
	kept := 0
	for _, budget := range budgets {
		if !budgeting.MonthlyIn(budget, start) {
			continue
		}
		own, begun := in, false
		if own.Period, begun = in.Period.For(budget, end); !begun {
			continue
		}
		budget = budgeting.WithDirectionOf(budget, own.Period.Anchor)
		view := budgeting.EvaluateViewBudget(budget, own)
		status := view.Status.Stands()
		if view.Valid && budgetKept(budget, status) {
			kept++
		}
	}
	return kept
}

func budgetKept(budget domain.Budget, status budgeting.Status) bool {
	if budget.IsSaving() {
		return status.Limit.IsPositive() && status.Spent.Amount >= status.Limit.Amount
	}
	return status.Spent.IsPositive() && status.Spent.Amount <= status.Limit.Amount
}
