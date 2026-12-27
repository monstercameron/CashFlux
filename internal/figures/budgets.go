// SPDX-License-Identifier: MIT

package figures

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/engineenv"
)

// budgetsLeft is what is left of all budgets together.
const budgetsLeft = "remaining_discretionary"

// ofBudgets reports whether budgeted returns a figure.
func (a About) ofBudgets() bool {
	return a.Name == budgetsLeft || a.Meaning == "budget.limit" || a.Meaning == "budget.spent"
}

// budgeted returns the figures of the budgets as the page Budgets has them: with the categories
// below, with what was carried over and added, with bills paid by transfer as spent, in the period of
// each budget, and in the main currency. A budget that cannot be worked out has none, and then neither has the sum.
func budgeted(d engineenv.Data) map[string]float64 {
	out := map[string]float64{}
	in := budgeting.ViewInput{
		Ledger: &d.Ledger, Transactions: d.Transactions, Accounts: d.Accounts, Categories: d.Categories, Recurring: d.Recurring,
		Rates: d.Rates, Base: d.Rates.Base, PoolRollover: d.PoolRollover, HouseholdMethod: d.HouseholdMethod,
		Period: budgeting.ViewPeriod{Anchor: d.Now, Now: d.Now.Add(12 * time.Hour), WeekStart: d.WeekStart, PayCycleAnchor: d.PayCycleAnchor},
	}
	left, complete := int64(0), true
	for _, base := range engineenv.BudgetVarBases(d.Budgets) {
		view := budgeting.EvaluateViewBudget(base.Budget, in)
		if view.Error != nil {
			complete = false
			continue
		}
		status := view.Status.WithPaid(view.Committed.PaidByTransfer)
		limit, errA := d.Rates.ToBase(status.Limit)
		spent, errB := d.Rates.ToBase(status.Spent)
		if errA != nil || errB != nil {
			complete = false
			continue
		}
		out[base.Prefix+"limit"] = d.Rates.TwoDecimals.Major(limit.Amount, d.Rates.Base)
		out[base.Prefix+"spent"] = d.Rates.TwoDecimals.Major(spent.Amount, d.Rates.Base)
		if !base.Budget.IsSaving() && !base.Budget.TrackingOnly {
			left += max(limit.Amount-spent.Amount, 0)
		}
	}
	if complete {
		out[budgetsLeft] = d.Rates.TwoDecimals.Major(left, d.Rates.Base)
	}
	return out
}
