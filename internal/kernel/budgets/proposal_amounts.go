// SPDX-License-Identifier: MIT

package budgets

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/budgetview"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// latestBaseInMonth returns the latest base limit in force for b during the
// calendar month containing day. For budgets shorter than a month that begin
// or change mid-month, this reads the last span of that month rather than the
// first period.
func latestBaseInMonth(b domain.Budget, day time.Time, weekStart time.Weekday, payday time.Time) (money.Money, error) {
	monthStart := dateutil.MonthStart(day)
	monthEnd := dateutil.AddMonths(monthStart, 1)
	spans := budgeting.PlanLimitSpans(b, monthStart, monthStart, monthEnd)
	if len(spans) > 0 {
		return budgeting.BudgetBaseAt(b, spans[len(spans)-1].LimitAt)
	}
	start, end := budgeting.PeriodRangeAnchored(b.Period, monthStart, weekStart, payday)
	return budgeting.BaseInPeriod(b, start, end)
}

// budgetAsSaved returns the budget record as SavePlan would leave it if saved
// with amount for the planned month.
func (p *planner) budgetAsSaved(row planRow, amount money.Money) (domain.Budget, error) {
	if row.New {
		b := row.budget
		b.Limit = amount
		return budgeting.StartBudget(b, p.month, p.weekStart, p.payday), nil
	}
	if amount == row.Current {
		return row.budget, nil
	}
	own := p.calendar
	own.day = p.month
	return own.newAmount(row.budget, amount.Amount)
}

// settledOf returns the part of a budget's month that no new amount changes: the days of a week that began in
// the month before, which keep the amount they have.
func (p *planner) settledOf(row planRow) (int64, error) {
	if row.New || !budgeting.AmountStart(row.budget.Period, p.month, p.weekStart, p.payday).After(p.month) {
		return 0, nil
	}
	return p.rowMonthlyWith(row, money.Zero(row.budget.Limit.Currency))
}

// rowMonthly returns what row contributes to Page in the planned month with
// its currently proposed amount.
func (p *planner) rowMonthly(row planRow) (int64, error) {
	return p.rowMonthlyWith(row, row.Amount)
}

// rowMonthlyWith returns what row would contribute to Page in the planned month
// if saved with amount, using budgetview.WindowPlan / SavingWindowPlan so
// mid-month starts and changes match the Budgets page to the cent.
func (p *planner) rowMonthlyWith(row planRow, amount money.Money) (int64, error) {
	saved, err := p.budgetAsSaved(row, amount)
	if err != nil {
		return 0, err
	}
	statuses := []budgeting.Status{{Budget: saved}}
	var planned int64
	var issues []budgeting.ViewIssue
	if row.budget.IsSaving() {
		planned, _, issues = budgetview.SavingWindowPlan(statuses, p.month, p.to, p.rates)
	} else {
		planned, _, issues = budgetview.WindowPlan(statuses, p.month, p.to, p.rates)
	}
	if err := nonRateIssueErr(issues); err != nil {
		return 0, err
	}
	return planned, nil
}
