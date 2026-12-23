// SPDX-License-Identifier: MIT

package budgetview

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// WindowPlan totals each budget's history-aware monthly plan over
// the same calendar window used by the headline spend. Partial months are
// prorated by their covered calendar days.
func WindowPlan(statuses []budgeting.Status, start, end time.Time, rates currency.Rates) (int64, int, []budgeting.ViewIssue) {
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
		budgets := make([]domain.Budget, 0, len(statuses))
		for _, status := range statuses {
			if status.Error != nil || status.Budget.IsSaving() {
				continue
			}
			budget := status.Budget
			// A limit counts from the first day of a period of the budget. One of a month or longer
			// has none within the month; a shorter one can have a new limit since the month began.
			at := monthStart
			switch budget.Period {
			case domain.PeriodWeekly, domain.PeriodBiweekly, domain.PeriodSemimonthly:
				at = coveredStart
				// One that began within the month counts for all of it, as its spending does.
				if begins := dateutil.DayStart(budget.EffectiveFrom); begins.Before(coveredEnd) {
					at = later(at, begins)
				}
			}
			base, err := budgeting.BudgetBaseAt(budget, at)
			if !status.Start.IsZero() && status.Start.Equal(at) && status.Base.Currency != "" {
				base = status.Base
			}
			if err != nil {
				excluded++
				issues = append(issues, budgeting.ViewIssue{BudgetID: budget.ID, Operation: "resolve viewed-period budget limit", Err: err})
				continue
			}
			budget.Limit = base
			budgets = append(budgets, budget)
		}
		normalized, normalizeErr := budgeting.NormalizeBudgets(budgets, domain.PeriodMonthly, rates)
		excluded += normalized.Excluded
		issues = append(issues, normalized.Issues...)
		monthPlan := normalized.Total
		coveredDays := daysBetween(coveredStart, coveredEnd)
		monthDays := daysBetween(monthStart, monthEnd)
		if coveredDays < monthDays {
			monthPlan, normalizeErr = monthPlan.MulDiv(coveredDays, monthDays, money.RoundHalfAwayFromZero)
		}
		if normalizeErr != nil && normalized.Excluded == 0 {
			issues = append(issues, budgeting.ViewIssue{Operation: "scale headline plan to viewed window", Err: normalizeErr})
			excluded++
		}
		total, normalizeErr = money.Add(total, monthPlan.Amount)
		if normalizeErr != nil {
			issues = append(issues, budgeting.ViewIssue{Operation: "sum headline budget plan", Err: normalizeErr})
			return 0, excluded + 1, budgeting.DeduplicateViewIssues(issues)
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
