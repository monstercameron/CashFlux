// SPDX-License-Identifier: MIT

package budgets_test

import (
	"errors"
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBudgetRefusesAmountAboveMax(t *testing.T) {
	_, api := household(t)
	huge := money.New(math.MaxInt64, "USD")
	_, err := api.Add(t.Context(), budgets.Draft{
		ID:          "huge",
		Name:        "Huge",
		OwnerID:     budgets.Shared,
		CategoryIDs: []string{"groceries"},
		Period:      budgets.Monthly,
		Amount:      huge,
	})
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || len(invalid.Problems) == 0 || invalid.Problems[0].Code != budgets.ProblemTooLarge {
		t.Fatalf("Add huge budget: got %v, want %s", err, budgets.ProblemTooLarge)
	}
	if invalid.Problems[0].Field != "amount" {
		t.Errorf("Add huge budget field = %q, want amount", invalid.Problems[0].Field)
	}

	// Also refuse 50000000000000000.00 (5_000_000_000_000_000_000 minor units).
	big := money.New(5_000_000_000_000_000_000, "USD")
	_, err = api.Add(t.Context(), budgets.Draft{
		ID:          "big",
		Name:        "Big",
		OwnerID:     budgets.Shared,
		CategoryIDs: []string{"groceries"},
		Period:      budgets.Monthly,
		Amount:      big,
	})
	if !errors.As(err, &invalid) || len(invalid.Problems) == 0 || invalid.Problems[0].Code != budgets.ProblemTooLarge {
		t.Fatalf("Add 5e18 budget: got %v, want %s", err, budgets.ProblemTooLarge)
	}
}
