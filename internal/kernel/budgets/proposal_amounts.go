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
	own = own.of(row.budget)
	return budgeting.LimitFrom(row.budget, amount.Amount, own.day, p.weekStart, p.payday)
}

// rowMonthly returns what row contributes to Page in the planned month with
// its currently proposed amount.
func (p *planner) rowMonthly(row planRow) (int64, error) {
	return p.rowMonthlyWith(row, row.Amount)
}

// rowMonthlyWith returns what row would contribute to Page in the planned month
// if saved with amount, using budgetview.WindowPlan for spending budgets so
// mid-month starts and changes match the Budgets page to the cent.
func (p *planner) rowMonthlyWith(row planRow, amount money.Money) (int64, error) {
	if row.budget.IsSaving() {
		saved, err := p.budgetAsSaved(row, amount)
		if err != nil {
			return 0, err
		}
		own, _ := p.figures.Period.For(saved, p.to)
		start, end := budgeting.PeriodRangeAnchored(saved.Period, own.Anchor, p.weekStart, p.payday)
		win, err := budgeting.ActivePeriod(saved, start, end)
		if err != nil {
			return 0, err
		}
		return p.perMonth(saved, win.Base)
	}
	saved, err := p.budgetAsSaved(row, amount)
	if err != nil {
		return 0, err
	}
	planned, _, issues := budgetview.WindowPlan([]budgeting.Status{{Budget: saved}}, p.month, p.to, p.rates)
	if err := nonRateIssueErr(issues); err != nil {
		return 0, err
	}
	return planned, nil
}
