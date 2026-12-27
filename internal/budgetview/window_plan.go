// SPDX-License-Identifier: MIT

package budgetview

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// WindowPlan totals each spending budget's history-aware monthly plan over
// the same calendar window used by the headline spend. Partial months are
// prorated by their covered calendar days. For budgets shorter than a month,
// each part of the month counts with the limit in force during that part.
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
	firstMonth := time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, start.Location())
	var total int64
	excluded := 0
	var issues []budgeting.ViewIssue
	for monthStart := firstMonth; monthStart.Before(end); monthStart = monthStart.AddDate(0, 1, 0) {
		monthEnd := monthStart.AddDate(0, 1, 0)
		coveredStart := later(start, monthStart)
		coveredEnd := earlier(end, monthEnd)
		if !coveredEnd.After(coveredStart) {
			continue
		}
		monthDays := daysBetween(monthStart, monthEnd)
		for _, status := range statuses {
			if status.Error != nil || status.Budget.IsSaving() != wantSaving {
				continue
			}
			budget := status.Budget
			spans := budgeting.PlanLimitSpans(budget, monthStart, coveredStart, coveredEnd)
			budgetExcluded := false
			for _, span := range spans {
				base, err := budgeting.BudgetBaseAt(budget, span.LimitAt)
				if !status.Start.IsZero() && status.Start.Equal(span.LimitAt) && status.Base.Currency != "" && budgeting.ActiveOn(budget, status.Start) {
					base = status.Base
				}
				if err != nil {
					if !budgetExcluded {
						excluded++
						budgetExcluded = true
					}
					issues = append(issues, budgeting.ViewIssue{BudgetID: budget.ID, Operation: "resolve viewed-period budget limit", Err: err})
					continue
				}
				segBudget := budget
				segBudget.Limit = base
				normalized, normalizeErr := budgeting.NormalizeBudgets([]domain.Budget{segBudget}, domain.PeriodMonthly, rates)
				if normalized.Excluded > 0 {
					if !budgetExcluded {
						excluded += normalized.Excluded
						budgetExcluded = true
					}
					issues = append(issues, normalized.Issues...)
					continue
				}
				issues = append(issues, normalized.Issues...)
				spanPlan := normalized.Total
				spanDays := daysBetween(span.Start, span.End)
				if spanDays < monthDays {
					spanPlan, normalizeErr = spanPlan.MulDiv(spanDays, monthDays, money.RoundHalfAwayFromZero)
				}
				if normalizeErr != nil {
					if !budgetExcluded {
						excluded++
						budgetExcluded = true
					}
					issues = append(issues, budgeting.ViewIssue{BudgetID: budget.ID, Operation: "scale headline plan to viewed window", Err: normalizeErr})
					continue
				}
				total, normalizeErr = money.Add(total, spanPlan.Amount)
				if normalizeErr != nil {
					issues = append(issues, budgeting.ViewIssue{Operation: "sum headline budget plan", Err: normalizeErr})
					return 0, excluded + 1, budgeting.DeduplicateViewIssues(issues)
				}
			}
		}
	}
	return total, excluded, budgeting.DeduplicateViewIssues(issues)
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func daysBetween(start, end time.Time) int64 {
	startDate := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)
	endDate := time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, time.UTC)
	return int64(endDate.Sub(startDate) / (24 * time.Hour))
}
