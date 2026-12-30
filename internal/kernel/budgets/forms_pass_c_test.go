// SPDX-License-Identifier: MIT

package budgets_test

import (
	"errors"
	"reflect"
	"strings"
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

func TestAddBudgetWithDeletedCategoryFlagsOnlyCategories(t *testing.T) {
	_, api := household(t)
	_, err := api.Add(t.Context(), budgets.Draft{
		ID:          "gone-cat",
		OwnerID:     budgets.Shared,
		CategoryIDs: []string{"gone"},
		Period:      budgets.Monthly,
		Amount:      usd(75_00),
	})
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("Add with gone category err = %v, want *kernel.InvalidError", err)
	}
	var hasCategories, hasName bool
	for _, p := range invalid.Problems {
		if p.Code == budgets.ProblemCategory {
			hasCategories = true
		}
		if p.Code == budgets.ProblemName {
			hasName = true
		}
	}
	if !hasCategories {
		t.Errorf("problems = %+v, want ProblemCategory", invalid.Problems)
	}
	if hasName {
		t.Errorf("problems = %+v, must not flag optional name when the category is gone", invalid.Problems)
	}
}

func TestEditBudgetWithDeletedAlsoCategoryFlagsAlso(t *testing.T) {
	_, api := household(t)
	cur := form(t, api, "groceries-budget", date(3, 1))
	draft := cur.Draft
	draft.CategoryIDs = append(draft.CategoryIDs, "gone-also")
	_, err := api.Edit(t.Context(), budgets.Edit{Draft: draft, Stamp: cur.Stamp})
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("Edit with gone also category err = %v, want *kernel.InvalidError", err)
	}
	if len(invalid.Problems) != 1 || invalid.Problems[0].Field != "also" || invalid.Problems[0].Code != budgets.ProblemCategory {
		t.Errorf("problems = %+v, want [{Field:also Code:ProblemCategory}]", invalid.Problems)
	}
}

func TestAddBudgetWithoutCategoryAndZeroAmountFlagsBoth(t *testing.T) {
	_, api := household(t)
	_, err := api.Add(t.Context(), budgets.Draft{
		ID:      "empty-both",
		OwnerID: budgets.Shared,
		Period:  budgets.Monthly,
		Amount:  usd(0),
	})
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("Add without category and zero amount err = %v, want *kernel.InvalidError", err)
	}
	var hasCategories, hasAmount bool
	for _, p := range invalid.Problems {
		if p.Field == "categories" {
			hasCategories = true
		}
		if p.Field == "amount" {
			hasAmount = true
		}
	}
	if !hasCategories || !hasAmount {
		t.Errorf("problems = %+v, want both categories and amount flagged at once", invalid.Problems)
	}
}

func TestAddRefusesMergedCategoryIDAsNewCategory(t *testing.T) {
	f, api := household(t)
	f.Store.Write(t, "appkv", kernel.MergesKey, `{"old-food":"groceries"}`)
	before := f.Store.Dump()

	_, err := api.Add(t.Context(), budgets.Draft{
		ID:          "merged-cat-budget",
		OwnerID:     budgets.Shared,
		NewCategory: "old-food",
		Period:      budgets.Monthly,
		Amount:      usd(100_00),
	})
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("Add with merged category ID err = %v, want *kernel.InvalidError", err)
	}
	if len(invalid.Problems) != 1 || invalid.Problems[0].Field != "categories" || invalid.Problems[0].Code != budgets.ProblemCategory {
		t.Errorf("problems = %+v, want [{Field:categories Code:ProblemCategory}]", invalid.Problems)
	}
	if after := f.Store.Dump(); !reflect.DeepEqual(after, before) {
		t.Errorf("store changed after refusing merged category ID")
	}
}

func TestBudgetAndNewCategoryNameLengthLimit(t *testing.T) {
	_, api := household(t)
	longName := strings.Repeat("ñ", 121)
	okName := strings.Repeat("ñ", 120)

	if _, err := api.Add(t.Context(), budgets.Draft{
		ID:          "long-cat",
		OwnerID:     budgets.Shared,
		NewCategory: longName,
		Period:      budgets.Monthly,
		Amount:      usd(50_00),
	}); err == nil {
		t.Fatalf("Add with 121-rune NewCategory succeeded, want error")
	} else {
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) || len(invalid.Problems) != 1 || invalid.Problems[0].Field != "categories" || invalid.Problems[0].Code != "categories.problem.nameTooLong" || !reflect.DeepEqual(invalid.Problems[0].Args, []any{120}) {
			t.Fatalf("Add long NewCategory = %v, want categories/categories.problem.nameTooLong [120]", err)
		}
	}

	if _, err := api.Add(t.Context(), budgets.Draft{
		ID:          "long-name",
		Name:        longName,
		OwnerID:     budgets.Shared,
		CategoryIDs: []string{"groceries"},
		Period:      budgets.Monthly,
		Amount:      usd(50_00),
	}); err == nil {
		t.Fatalf("Add with 121-rune Name succeeded, want error")
	} else {
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) || len(invalid.Problems) != 1 || invalid.Problems[0].Field != "name" || invalid.Problems[0].Code != "categories.problem.nameTooLong" || !reflect.DeepEqual(invalid.Problems[0].Args, []any{120}) {
			t.Fatalf("Add long Name = %v, want name/categories.problem.nameTooLong [120]", err)
		}
	}

	if _, err := api.Add(t.Context(), budgets.Draft{
		ID:          "ok-cat",
		Name:        okName,
		OwnerID:     budgets.Shared,
		NewCategory: okName,
		Period:      budgets.Monthly,
		Amount:      usd(50_00),
	}); err != nil {
		t.Fatalf("Add with 120-rune Name and NewCategory failed: %v", err)
	}
}
