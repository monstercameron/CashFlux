// SPDX-License-Identifier: MIT

package appstate

import (
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestEngineRecordsCarriesHouseholdBudgetMethod(t *testing.T) {
	a, err := New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	a.now = func() time.Time { return time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC) }

	s := a.Settings()
	s.BudgetMethodology = string(budgeting.MethodEnvelope)
	if err := a.PutSettings(s); err != nil {
		t.Fatal(err)
	}
	data := a.EngineRecords()
	if data.HouseholdMethod != budgeting.MethodEnvelope {
		t.Fatalf("EngineRecords().HouseholdMethod = %q, want %q", data.HouseholdMethod, budgeting.MethodEnvelope)
	}

	if err := a.PutAccount(domain.Account{
		ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking,
		OpeningBalance: money.New(100000, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.PutCategory(domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense}); err != nil {
		t.Fatal(err)
	}
	if err := a.PutBudgetAt(domain.Budget{
		ID: "b-food", Name: "Food", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, CategoryID: "food",
		Period: domain.PeriodMonthly, Limit: money.New(20000, "USD"),
		RolloverStart: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
		EffectiveFrom: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
	}, time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	// Spent $100 in May (leaves $100 carried into June), then $250 in June (within $300 envelope).
	if err := a.PutTransaction(domain.Transaction{
		ID: "tx-may", AccountID: "chk", CategoryID: "food", Date: time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC),
		Payee: "Market", Desc: "Groceries", Amount: money.New(-10000, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.PutTransaction(domain.Transaction{
		ID: "tx-jun", AccountID: "chk", CategoryID: "food", Date: time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC),
		Payee: "Market", Desc: "Groceries", Amount: money.New(-25000, "USD"),
	}); err != nil {
		t.Fatal(err)
	}

	data = a.EngineRecords()
	data.Rates = a.Settings().RatesIn("USD")
	data.Now = a.clock()
	in := engineenv.HealthInputs(data)
	if !in.HasBudgets || in.BudgetAdherencePct != 100 {
		t.Fatalf("HealthInputs HasBudgets=%v BudgetAdherencePct=%d, want true/100 when envelope carries $100 from May", in.HasBudgets, in.BudgetAdherencePct)
	}

	importCtx := a.newImportAutomationContext(nil)
	if got := importCtx.vars["health_budget"]; got != 100 {
		t.Fatalf("import automation health_budget = %v, want 100 when envelope carries $100 from May", got)
	}
}
