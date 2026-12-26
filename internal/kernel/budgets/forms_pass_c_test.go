// SPDX-License-Identifier: MIT

package budgets_test

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
)

func TestAddBudgetWithoutCategoryFlagsOnlyCategories(t *testing.T) {
	_, api := household(t)
	_, err := api.Add(t.Context(), budgets.Draft{
		ID:      "empty-cat",
		OwnerID: budgets.Shared,
		Period:  budgets.Monthly,
		Amount:  usd(100_00),
	})
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("Add without category err = %v, want *kernel.InvalidError", err)
	}
	var hasCategories, hasName bool
	for _, p := range invalid.Problems {
		if p.Field == "categories" {
			hasCategories = true
		}
		if p.Field == "name" {
			hasName = true
		}
	}
	if !hasCategories {
		t.Errorf("problems = %+v, want a problem on categories", invalid.Problems)
	}
	if hasName {
		t.Errorf("problems = %+v, must not flag optional name when no category is chosen", invalid.Problems)
	}
}
