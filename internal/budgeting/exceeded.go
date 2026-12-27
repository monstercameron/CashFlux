// SPDX-License-Identifier: MIT

package budgeting

import "github.com/monstercameron/CashFlux/internal/domain"

// IsOver reports whether a budget is over its limit, with all that is gone of it, see Status.Stands. One that
// cannot be evaluated or has not begun is not.
func IsOver(budget domain.Budget, in ViewInput) bool {
	if !in.Period.Begun(budget) {
		return false
	}
	view := EvaluateViewBudget(budget, in)
	return view.Valid && view.Status.Stands().State == StateOver
}

func everydayOver(in ViewInput) bool {
	v, ok := in.EverydayBudget()
	return ok && v.Status.State == StateOver
}

// NewlyOver returns the ids of the budgets that a change pushed over their limit: they are over it
// with the budgets and transactions as they are now, and were not with those from before. In the flex method
// it is EverydayID when the everyday amount is.
func NewlyOver(before []domain.Budget, then ViewInput, after []domain.Budget, now ViewInput) []string {
	earlier := make(map[string]domain.Budget, len(before))
	for _, budget := range before {
		earlier[budget.ID] = budget
	}
	var out []string
	for _, budget := range OneByOne(after, now.HouseholdMethod) {
		if !IsOver(budget, now) {
			continue
		}
		if old, ok := earlier[budget.ID]; !ok || !IsOver(old, then) {
			out = append(out, budget.ID)
		}
	}
	if everydayOver(now) && !everydayOver(then) {
		out = append(out, EverydayID)
	}
	return out
}
