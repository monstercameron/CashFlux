// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestAutoBudgetImpactIncludesNewHouseholdOverIndividual143(t *testing.T) {
	budgets := []domain.Budget{
		{ID: "b-groc", CategoryID: "groc", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, Period: domain.PeriodMonthly, Limit: money.New(50000, "USD")},
		{ID: "b-shop-ind", CategoryID: "shopping", Scope: domain.ScopeIndividual, OwnerID: "alice", Period: domain.PeriodMonthly, Limit: money.New(20000, "USD")},
	}
	got, err := AutoBudgetImpactWithRates(budgets, 500000, map[string]int64{"shopping": 26998}, currency.Rates{Base: "USD"})
	if err != nil {
		t.Fatalf("AutoBudgetImpactWithRates: %v", err)
	}
	if got.BudgetedBefore != 50000 || got.BudgetedAfter != 76998 {
		t.Fatalf("impact = before:%d after:%d, want 50000 -> 76998", got.BudgetedBefore, got.BudgetedAfter)
	}
}

func TestEvaluateViewBudgetExcludesFutureDatedExpensesFromActivePace144(t *testing.T) {
	start := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	nowActive := time.Date(2026, 7, 1, 8, 0, 0, 0, time.UTC)
	nowClosed := time.Date(2026, 8, 5, 12, 0, 0, 0, time.UTC)
	rates := currency.Rates{Base: "USD"}

	b := domain.Budget{ID: "b-groc", Name: "Groceries", CategoryID: "groc", Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(50000, "USD")}
	txns := []domain.Transaction{
		{ID: "t-today", Date: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), CategoryID: "groc", Amount: money.New(-2850, "USD")},
		{ID: "t-future", Date: time.Date(2026, 7, 3, 0, 0, 0, 0, time.UTC), CategoryID: "groc", Amount: money.New(-31400, "USD")},
	}
	ledger := NewNettedLedger(txns)

	// On July 1 at 8:00 AM, the July 3 charge must NOT count in Spent so far or pace projection.
	active := EvaluateViewBudget(b, ViewInput{
		Ledger: &ledger, Rates: rates, Base: "USD",
		Period: ResolveViewPeriod(start, end, nowActive, time.Sunday, time.Time{}),
	})
	if active.Error != nil {
		t.Fatalf("active EvaluateViewBudget: %v", active.Error)
	}
	if active.Status.Spent.Amount != 2850 {
		t.Fatalf("active Spent = %d, want 2850 (excluding July 3 future charge)", active.Status.Spent.Amount)
	}

	// Once July has closed, both July 1 and July 3 count.
	closed := EvaluateViewBudget(b, ViewInput{
		Ledger: &ledger, Rates: rates, Base: "USD",
		Period: ResolveViewPeriod(start, end, nowClosed, time.Sunday, time.Time{}),
	})
	if closed.Error != nil {
		t.Fatalf("closed EvaluateViewBudget: %v", closed.Error)
	}
	if closed.Status.Spent.Amount != 34250 {
		t.Fatalf("closed Spent = %d, want 34250", closed.Status.Spent.Amount)
	}
}

func TestBuildAnnualGridCountsOverlappingPurchaseOnce147(t *testing.T) {
	rates := currency.Rates{Base: "USD"}
	now := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	bCat := domain.Budget{ID: "b-din", Name: "Dining", CategoryID: "dining", Period: domain.PeriodMonthly, Limit: money.New(10000, "USD")}
	bTag := domain.Budget{ID: "b-trip", Name: "Trip", TrackedTags: []string{"trip"}, Period: domain.PeriodMonthly, Limit: money.New(10000, "USD")}
	txns := []domain.Transaction{
		{ID: "t1", Date: time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC), CategoryID: "dining", Tags: []string{"trip"}, Amount: money.New(-6000, "USD")},
	}
	ledger := NewNettedLedger(txns)
	grid, err := BuildAnnualGrid([]domain.Budget{bCat, bTag}, ledger, 2026, rates, time.Sunday, now, nil)
	if err != nil {
		t.Fatalf("BuildAnnualGrid: %v", err)
	}
	// Each row keeps its own informative $60 figure.
	if grid.Rows[0].Cells[10].Actual.Amount != 6000 || grid.Rows[1].Cells[10].Actual.Amount != 6000 {
		t.Fatalf("row actuals = %d/%d, want 6000/6000", grid.Rows[0].Cells[10].Actual.Amount, grid.Rows[1].Cells[10].Actual.Amount)
	}
	// Household November and annual grand totals must count the $60 purchase once.
	if grid.MonthActualTotals[10].Amount != 6000 || grid.GrandActual.Amount != 6000 {
		t.Fatalf("grid totals = nov:%d grand:%d, want 6000/6000", grid.MonthActualTotals[10].Amount, grid.GrandActual.Amount)
	}
}
