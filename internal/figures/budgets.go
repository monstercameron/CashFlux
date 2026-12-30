// SPDX-License-Identifier: MIT

package figures

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/engineenv"
)

// budgetsLeft is what is left of all budgets together.
const budgetsLeft = "remaining_discretionary"

// ofBudgets reports whether budgeted returns a figure.
func (a About) ofBudgets() bool {
	return a.Name == budgetsLeft || slices.Contains([]string{"budget.limit", "budget.spent", "everyday.limit", "everyday.spent"}, a.Meaning)
}

// everydayFigure reports whether a figure is about the everyday amount of the flex method, which belongs to the
// whole household whoever looks.
func everydayFigure(a About, d engineenv.Data) bool {
	return a.Meaning != a.Name && strings.HasPrefix(a.Name, engineenv.EverydayVarPrefix) || a.Name == budgetsLeft && d.HouseholdMethod == budgeting.MethodFlex
}

// budgeted returns the figures of the budgets as the page Budgets has them: with the categories
// below, with what was carried over and added, with bills paid by transfer as spent, in the period of
// each budget, and in the main currency. A budget that cannot be worked out has none, and then neither has the sum.
// In the flex method the everyday amount is the budget and the single ones have no figures.
func budgeted(d engineenv.Data) map[string]float64 {
	out := map[string]float64{}
	in := d.BudgetInput()
	if d.HouseholdMethod == budgeting.MethodFlex {
		if everyday, ok := in.EverydayBudget(); ok && everyday.Valid {
			status := everyday.Status
			out[engineenv.EverydayVarPrefix+"limit"] = d.Rates.TwoDecimals.Major(status.Limit.Amount, d.Rates.Base)
			out[engineenv.EverydayVarPrefix+"spent"] = d.Rates.TwoDecimals.Major(status.Spent.Amount, d.Rates.Base)
			out[budgetsLeft] = d.Rates.TwoDecimals.Major(max(status.Remaining.Amount, 0), d.Rates.Base)
		}
		return out
	}
	left, complete := int64(0), true
	for _, base := range engineenv.BudgetVarBases(d.Budgets) {
		b := budgeting.WithDirectionOf(base.Budget, in.Period.Anchor)
		view := budgeting.EvaluateViewBudget(b, in)
		if view.Error != nil {
			complete = false
			continue
		}
		status := view.Status.Stands()
		limit, errA := d.Rates.ToBase(status.Limit)
		spent, errB := d.Rates.ToBase(status.Spent)
		if errA != nil || errB != nil {
			complete = false
			continue
		}
		out[base.Prefix+"limit"] = d.Rates.TwoDecimals.Major(limit.Amount, d.Rates.Base)
		out[base.Prefix+"spent"] = d.Rates.TwoDecimals.Major(spent.Amount, d.Rates.Base)
		if !b.IsSaving() && !b.TrackingOnly {
			left += max(limit.Amount-spent.Amount, 0)
		}
	}
	if complete {
		out[budgetsLeft] = d.Rates.TwoDecimals.Major(left, d.Rates.Base)
	}
	return out
}
