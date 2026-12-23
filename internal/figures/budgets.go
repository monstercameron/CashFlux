// SPDX-License-Identifier: MIT

package figures

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/engineenv"
)

// budgetsLeft is what is left of all budgets together.
const budgetsLeft = "remaining_discretionary"

// ofBudgets reports whether budgeted returns a figure.
func (a About) ofBudgets() bool {
	return a.Name == budgetsLeft || a.Meaning == "budget.limit" || a.Meaning == "budget.spent"
}

// budgeted returns the figures of the budgets as the page Budgets has them: with the categories
// below, with what was carried over and added, in the period of each budget, and in the main
// currency. A budget that cannot be worked out has none, and then neither has the sum.
func budgeted(d engineenv.Data) map[string]float64 {
	out := map[string]float64{}
	in := budgeting.ViewInput{
		Ledger: &d.Ledger, Transactions: d.Transactions, Categories: d.Categories, Recurring: d.Recurring,
		Rates: d.Rates, Base: d.Rates.Base, PoolRollover: d.PoolRollover,
		Period: budgeting.ViewPeriod{Anchor: d.Now, Now: d.Now.Add(12 * time.Hour), WeekStart: d.WeekStart, PayCycleAnchor: d.PayCycleAnchor},
	}
	left, complete := int64(0), true
	for _, base := range engineenv.BudgetVarBases(d.Budgets) {
		view := budgeting.EvaluateViewBudget(base.Budget, in)
		if view.Error != nil {
			complete = false
			continue
		}
		limit, errA := d.Rates.ToBase(view.Status.Limit)
		spent, errB := d.Rates.ToBase(view.Status.Spent)
		if errA != nil || errB != nil {
			complete = false
			continue
		}
		out[base.Prefix+"limit"] = currency.MajorFromMinor(limit.Amount, d.Rates.Base)
		out[base.Prefix+"spent"] = currency.MajorFromMinor(spent.Amount, d.Rates.Base)
		if !base.Budget.IsSaving() && !base.Budget.TrackingOnly {
			left += max(limit.Amount-spent.Amount, 0)
		}
	}
	if complete {
		out[budgetsLeft] = currency.MajorFromMinor(left, d.Rates.Base)
	}
	return out
}
