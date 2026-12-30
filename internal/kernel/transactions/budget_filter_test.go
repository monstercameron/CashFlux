// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

func seedGroceriesBudget(t *testing.T, f *kerneltest.Fixture) {
	t.Helper()
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
		ID: "b", Name: "Groceries", CategoryID: "groceries", Limit: usd(500_00),
		Period: domain.PeriodMonthly, OwnerID: domain.GroupOwnerID,
	})
}

// TestElsewhereWithBudget checks that searching within a budget reports matches on other days.
func TestElsewhereWithBudget(t *testing.T) {
	f, api := household(t)
	seedGroceriesBudget(t, f)
	if p := page(t, api, transactions.View{Search: "whole", BudgetID: "b"}); p.Elsewhere != 1 {
		t.Errorf("elsewhere %d, want 1 (whole-1 of February 10)", p.Elsewhere)
	}
}

// TestCalendarDayWithBudget checks that choosing a day outside the view's default month in the
// calendar still shows transactions counting toward the filtered budget.
func TestCalendarDayWithBudget(t *testing.T) {
	f, api := household(t)
	seedGroceriesBudget(t, f)
	c, err := api.Calendar(t.Context(), transactions.View{BudgetID: "b", Days: []time.Time{on(time.February, 10)}})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Chosen) != 1 {
		t.Errorf("%d rows on February 10, want 1 (whole-1, $40.00)", len(c.Chosen))
	}
}
