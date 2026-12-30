// SPDX-License-Identifier: MIT

package budgetview

import (
	"strconv"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// EntryBudgetImpactInput supplies the inputs for previewing how an in-progress
// expense affects its matching category budget (#152, #153, #154).
type EntryBudgetImpactInput struct {
	Budgets         []domain.Budget
	Categories      []domain.Category
	Recurring       []domain.Recurring
	Ledger          budgeting.NettedLedger
	Rates           currency.Rates
	Base            string
	WeekStart       time.Weekday
	HouseholdMethod budgeting.Methodology
	CategoryID      string
	EntryAmount     money.Money
	EntryDate       time.Time
	Now             time.Time
}

// EntryBudgetImpact is the deterministic budget-impact preview for Add Expense.
type EntryBudgetImpact struct {
	Found           bool
	BudgetName      string
	PeriodLabel     string
	IsCurrentPeriod bool
	Currency        string
	LeaveMinor      int64
	Over            bool
	Unavailable     bool
}

func formatImpactPeriod(p domain.Period, periodStart, now time.Time) string {
	switch p {
	case domain.PeriodYearly:
		return periodStart.Format("2006")
	case domain.PeriodQuarterly:
		q := (int(periodStart.Month())-1)/3 + 1
		return "Q" + strconv.Itoa(q) + " " + periodStart.Format("2006")
	default:
		if periodStart.Year() == now.Year() && periodStart.Month() == now.Month() {
			return "this month"
		}
		return periodStart.Format("January 2006")
	}
}
