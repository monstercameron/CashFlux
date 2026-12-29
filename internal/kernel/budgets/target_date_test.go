// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// TestTargetDateOutOfRangeMarksTargetDateField pins budgets-1 garbage G4: a target date outside
// 1900..2200 is refused with Field == "targetDate" instead of an unattached form-level error.
func TestTargetDateOutOfRangeMarksTargetDateField(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	api := budgets.New(f.Kernel)
	_, err := api.Add(t.Context(), budgets.Draft{
		ID: "far", Name: "Far future", CategoryIDs: []string{"food"},
		OwnerID: budgets.Shared, Period: budgets.Monthly, Amount: usd(10000),
		Target: budgets.Target{
			Kind:   budgets.ByDate,
			Amount: usd(50000),
			Date:   time.Date(9999, time.December, 31, 0, 0, 0, 0, time.UTC),
		},
	})
	if err == nil {
		t.Fatal("expected refusal for year 9999 target date")
	}
	invalid, ok := err.(*kernel.InvalidError)
	if !ok {
		t.Fatalf("expected *kernel.InvalidError, got %T: %v", err, err)
	}
	found := false
	for _, p := range invalid.Problems {
		if p.Field == "targetDate" {
			found = true
		}
	}
	if !found {
		t.Errorf("problems = %+v, want Field == \"targetDate\"", invalid.Problems)
	}
}
