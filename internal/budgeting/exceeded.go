// SPDX-License-Identifier: MIT

package budgeting

import "github.com/monstercameron/CashFlux/internal/domain"

// IsOver reports whether a budget is over its limit, with its bills that were paid by transfer. One that
// cannot be evaluated or has not begun is not.
func IsOver(budget domain.Budget, in ViewInput) bool {
	if !in.Period.Begun(budget) {
		return false
	}
	view := EvaluateViewBudget(budget, in)
	return view.Valid && view.Status.WithPaid(view.Committed.PaidByTransfer).State == StateOver
}

// NewlyOver returns the ids of the budgets that a change pushed over their limit: they are over it
// with the budgets and transactions as they are now, and were not with those from before.
func NewlyOver(before []domain.Budget, then ViewInput, after []domain.Budget, now ViewInput) []string {
	earlier := make(map[string]domain.Budget, len(before))
	for _, budget := range before {
		earlier[budget.ID] = budget
	}
	var out []string
	for _, budget := range after {
		if !IsOver(budget, now) {
			continue
		}
		if old, ok := earlier[budget.ID]; !ok || !IsOver(old, then) {
			out = append(out, budget.ID)
		}
	}
	return out
}
