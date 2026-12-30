// SPDX-License-Identifier: MIT

package budgetview

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// WindowPlan totals each spending budget's plan over the same calendar window used by
// the headline spend. Each month of the window counts with budgeting.PlanOf, so
// it is the same month as on every other page.
func WindowPlan(statuses []budgeting.Status, start, end time.Time, rates currency.Rates) (int64, int, []budgeting.ViewIssue) {
	return windowPlanFiltered(statuses, start, end, rates, false)
}

// SavingWindowPlan totals each saving budget's history-aware monthly plan over
// [start, end) using the exact same span and day-proration rules as WindowPlan.
func SavingWindowPlan(statuses []budgeting.Status, start, end time.Time, rates currency.Rates) (int64, int, []budgeting.ViewIssue) {
	return windowPlanFiltered(statuses, start, end, rates, true)
}

func windowPlanFiltered(statuses []budgeting.Status, start, end time.Time, rates currency.Rates, wantSaving bool) (int64, int, []budgeting.ViewIssue) {
	if !end.After(start) {
		return 0, 0, []budgeting.ViewIssue{{Operation: "resolve headline budget window", Err: fmt.Errorf("the window must end after it starts")}}
	}
	var total int64
	excluded := 0
	var issues []budgeting.ViewIssue
	for _, status := range statuses {
		if status.Error != nil || status.Budget.IsSaving() != wantSaving {
			continue
		}
		for from := start; from.Before(end); {
			next := time.Date(from.Year(), from.Month()+1, 1, 0, 0, 0, 0, start.Location())
			plan, err := budgeting.PlanOf(status.Budget, from, earlier(end, next), rates)
			if err != nil {
				excluded++
				issues = append(issues, budgeting.ViewIssue{BudgetID: status.Budget.ID, Operation: "plan the viewed days", Err: err})
				break
			}
			if total, err = money.Add(total, plan.Amount); err != nil {
				issues = append(issues, budgeting.ViewIssue{Operation: "sum headline budget plan", Err: err})
				return 0, excluded + 1, budgeting.DeduplicateViewIssues(issues)
			}
			from = next
		}
	}
	return total, excluded, budgeting.DeduplicateViewIssues(issues)
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
