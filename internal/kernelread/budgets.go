// SPDX-License-Identifier: MIT

package kernelread

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// LiveBudgets returns the budgets that are still in use, without those ended with a past month.
// Whoever lists, forms, chooses, searches, counts or alerts on budgets reads them here.
func LiveBudgets(r kernel.Reader) ([]domain.Budget, error) {
	items, err := BudgetsWithRemoved(r)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(items, func(b domain.Budget) bool { return !b.EndedOn.IsZero() }), nil
}

// BudgetsWithRemoved returns all budgets including those ended with a past month. It is only
// for calculations that must keep past months unchanged after a budget is deleted.
func BudgetsWithRemoved(r kernel.Reader) ([]domain.Budget, error) {
	return kernel.List(r, kernel.Budgets)
}
