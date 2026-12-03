// SPDX-License-Identifier: MIT

package budgetview

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestHeroSummarySeparatesUnderfundedSavingsFromOverBudget(t *testing.T) {
	statuses := []budgeting.Status{
		{Budget: domain.Budget{ID: "s1", Direction: domain.DirectionSpend}, State: budgeting.StateOver},
		{Budget: domain.Budget{ID: "s2", Direction: domain.DirectionSpend}, State: budgeting.StateOver},
		{Budget: domain.Budget{ID: "s3", Direction: domain.DirectionSpend}, State: budgeting.StateOver},
		{Budget: domain.Budget{ID: "sav1", Direction: domain.DirectionSave}, State: budgeting.StateOver},
	}
	h := BuildHeroSummary(statuses, 10000, 20000, 50, false, false)
	if h.OverBudget != 3 || h.NeedsFunding != 1 || h.NeedsAttention != 4 {
		t.Fatalf("HeroSummary = %+v, want OverBudget=3 NeedsFunding=1 NeedsAttention=4", h)
	}
	if MatchesHealthFilter(statuses[3], string(FilterOver)) {
		t.Fatal("underfunded saving target must not match FilterOver")
	}
	if !MatchesHealthFilter(statuses[3], string(FilterNeedsAttention)) {
		t.Fatal("underfunded saving target must match FilterNeedsAttention")
	}
}

func TestAnnualPlanTotalMatchesAnnualGridAndExcludesSavings(t *testing.T) {
	budgets := []domain.Budget{
		{ID: "yr", Name: "Annual", CategoryID: "c1", Period: domain.PeriodYearly, Limit: money.New(100000, "USD")},
		{ID: "sav", Name: "Savings", CategoryID: "c2", Period: domain.PeriodMonthly, Limit: money.New(10000, "USD"), Direction: domain.DirectionSave},
	}
	rates := currency.Rates{Base: "USD"}
	grid, err := budgeting.BuildAnnualGrid(budgets, nil, 2026, rates, time.Monday, time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC), nil)
	if err != nil {
		t.Fatal(err)
	}
	summary := SummarizeAnnual(grid, 11)
	headerTotal := AnnualPlanTotal(budgets, "USD", rates)
	if headerTotal != summary.PlanTotal.Amount || headerTotal != 100000 {
		t.Fatalf("header=%d summary=%d, want exact 100000", headerTotal, summary.PlanTotal.Amount)
	}
	if summary.RowCount != 1 {
		t.Fatalf("RowCount = %d, want 1 spending budget", summary.RowCount)
	}
}
