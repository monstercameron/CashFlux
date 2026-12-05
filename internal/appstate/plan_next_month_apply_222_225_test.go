// SPDX-License-Identifier: MIT

package appstate

import (
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/budgetview"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestPlanNextMonthApplyPreservesDecemberAndPersistsZeroAndMixedCadences(t *testing.T) {
	app, err := New(io.Discard, false)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	dec := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	jan := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

	// Seed monthly + weekly + yearly budgets in December.
	for _, cat := range []domain.Category{
		{ID: "c-dining", Name: "Dining", Kind: domain.KindExpense},
		{ID: "c-weekly", Name: "Everyday", Kind: domain.KindExpense},
		{ID: "c-yearly", Name: "Travel", Kind: domain.KindExpense},
	} {
		if err := app.PutCategory(cat); err != nil {
			t.Fatalf("PutCategory: %v", err)
		}
	}
	initialBudgets := []domain.Budget{
		{ID: "b-dining", Name: "Dining", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, CategoryID: "c-dining", Period: domain.PeriodMonthly, Limit: money.New(30000, "USD")},
		{ID: "b-weekly", Name: "Everyday", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, CategoryID: "c-weekly", Period: domain.PeriodWeekly, Limit: money.New(6000, "USD")},
		{ID: "b-yearly", Name: "Travel", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, CategoryID: "c-yearly", Period: domain.PeriodYearly, Limit: money.New(300000, "USD")},
	}
	if err := app.PutBudgetsAtomicAt(initialBudgets, dec); err != nil {
		t.Fatalf("seed PutBudgetsAtomicAt: %v", err)
	}

	// Build a Plan next month for Jan 2027: set Dining to $0 (#225), and scale
	// weekly & yearly (#222, #223).
	plan := budgetview.NextMonthPlan{
		SourceMonth:  dec,
		DestMonth:    jan,
		Currency:     "USD",
		CeilingMinor: 40000,
		Rows: []budgetview.NextMonthRow{
			{BudgetID: "b-dining", Name: "Dining", Currency: "USD", Period: domain.PeriodMonthly, CurrentLimitMinor: 30000, ProposedMinor: 0},
			{BudgetID: "b-weekly", Name: "Everyday", Currency: "USD", Period: domain.PeriodWeekly, CurrentLimitMinor: 26000, ProposedMinor: 20000},
			{BudgetID: "b-yearly", Name: "Travel", Currency: "USD", Period: domain.PeriodYearly, CurrentLimitMinor: 25000, ProposedMinor: 20000},
		},
	}
	changed := plan.ApplyToBudgets(app.Budgets())
	if err := app.PutBudgetsAtomicAt(changed, jan); err != nil {
		t.Fatalf("PutBudgetsAtomicAt(jan): %v", err)
	}

	// Verify December is untouched (#223) and January reflects $0 Dining (#225)
	// and updated weekly/yearly limits (#222).
	byID := map[string]domain.Budget{}
	for _, b := range app.Budgets() {
		byID[b.ID] = b
	}
	decDining, err := budgeting.BudgetBaseAt(byID["b-dining"], dec)
	if err != nil || decDining.Amount != 30000 {
		t.Fatalf("Dec Dining = %v (err=%v), want 30000", decDining, err)
	}
	janDining, err := budgeting.BudgetBaseAt(byID["b-dining"], jan)
	if err != nil || janDining.Amount != 0 {
		t.Fatalf("Jan Dining = %v (err=%v), want 0 (#225)", janDining, err)
	}
	decYearly, err := budgeting.BudgetBaseAt(byID["b-yearly"], dec)
	if err != nil || decYearly.Amount != 300000 {
		t.Fatalf("Dec Travel = %v (err=%v), want 300000 (#223)", decYearly, err)
	}
	janYearly, err := budgeting.BudgetBaseAt(byID["b-yearly"], jan)
	if err != nil || janYearly.Amount != 240000 {
		t.Fatalf("Jan Travel = %v (err=%v), want 240000 (#222)", janYearly, err)
	}
	decWeekly, err := budgeting.BudgetBaseAt(byID["b-weekly"], dec)
	if err != nil || decWeekly.Amount != 6000 {
		t.Fatalf("Dec Everyday = %v (err=%v), want 6000 (#223)", decWeekly, err)
	}
	janWeekly, err := budgeting.BudgetBaseAt(byID["b-weekly"], jan)
	if err != nil || janWeekly.Amount == 6000 {
		t.Fatalf("Jan Everyday = %v (err=%v), want updated weekly amount (#222)", janWeekly, err)
	}
}
