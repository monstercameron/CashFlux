package appstate

import (
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestCreateFirstBudgetInEmptyWorkspaceWithEmptyPrefs202(t *testing.T) {
	app, err := New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate an empty-string prefs KV entry left by workspace reset.
	if err := app.Store().SetSettingKV("cashflux:prefs", ""); err != nil {
		t.Fatal(err)
	}
	newCat := &domain.Category{ID: "cat-qa-food", Name: "QA Food", Kind: domain.KindExpense}
	b := domain.Budget{
		ID:         "b-qa-food",
		Name:       "QA Food",
		Scope:      domain.ScopeShared,
		OwnerID:    domain.GroupOwnerID,
		CategoryID: newCat.ID,
		Period:     domain.PeriodMonthly,
		Limit:      money.New(20000, "USD"),
	}
	if err := app.CreateBudgetWithCategoryAt(newCat, b, time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("CreateBudgetWithCategoryAt failed on empty workspace: %v", err)
	}
	if len(app.Budgets()) != 1 || len(app.Categories()) != 1 {
		t.Fatalf("expected 1 budget and 1 category, got %d budgets, %d categories", len(app.Budgets()), len(app.Categories()))
	}
}

func TestDecemberBudgetDoesNotAlterNovemberPlan197(t *testing.T) {
	app, err := New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	dec := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	nov := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	decStart := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	newCat := &domain.Category{ID: "cat-dec", Name: "Holiday Gifts", Kind: domain.KindExpense}
	b := domain.Budget{
		ID:         "b-dec",
		Name:       "Holiday Gifts",
		Scope:      domain.ScopeShared,
		OwnerID:    domain.GroupOwnerID,
		CategoryID: newCat.ID,
		Period:     domain.PeriodMonthly,
		Limit:      money.New(12000, "USD"),
	}
	if err := app.CreateBudgetWithCategoryAt(newCat, b, dec); err != nil {
		t.Fatalf("CreateBudgetWithCategoryAt: %v", err)
	}
	saved := app.Budgets()[0]
	if !saved.EffectiveFrom.Equal(decStart) {
		t.Fatalf("EffectiveFrom = %v, want %v", saved.EffectiveFrom, decStart)
	}
	novBase, err := budgeting.BudgetBaseAt(saved, nov)
	if err != nil {
		t.Fatalf("BudgetBaseAt(nov): %v", err)
	}
	if novBase.Amount != 0 {
		t.Fatalf("November base for December-created budget = %d, want 0", novBase.Amount)
	}
	decBase, err := budgeting.BudgetBaseAt(saved, decStart)
	if err != nil {
		t.Fatalf("BudgetBaseAt(dec): %v", err)
	}
	if decBase.Amount != 12000 {
		t.Fatalf("December base = %d, want 12000", decBase.Amount)
	}
}
