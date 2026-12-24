// SPDX-License-Identifier: MIT

package appstate

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBC6N1PriceCreepPreviewNamesTheBudget(t *testing.T) {
	a := newApp(t, false)
	a.now = func() time.Time { return moneyDate("2026-10-19") }
	for _, category := range []domain.Category{
		{ID: "entertainment", Name: "Entertainment", Kind: domain.KindExpense},
		{ID: "streaming", Name: "Streaming", Kind: domain.KindExpense, ParentID: "entertainment"},
	} {
		if err := a.PutCategory(category); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.PutAccount(domain.Account{
		ID: "alice-checking", Name: "Checking", OwnerID: "alice", Scope: domain.ScopeIndividual,
		Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
	}); err != nil {
		t.Fatal(err)
	}
	for _, budget := range []domain.Budget{
		{ID: "a-entertainment", Name: "Entertainment", OwnerID: "alice", Scope: domain.ScopeIndividual, CategoryID: "entertainment", Period: domain.PeriodMonthly, Limit: money.New(30000, "USD")},
		{ID: "z-streaming", Name: "Streaming", OwnerID: "alice", Scope: domain.ScopeIndividual, CategoryID: "streaming", Period: domain.PeriodMonthly, Limit: money.New(10000, "USD")},
		{ID: "wrong-owner", Name: "Other person's Streaming", OwnerID: "bob", Scope: domain.ScopeIndividual, CategoryID: "streaming", Period: domain.PeriodMonthly, Limit: money.New(50000, "USD")},
	} {
		if err := a.PutBudget(budget); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.PutRecurring(domain.Recurring{
		ID: "netflix", Label: "Netflix", AccountID: "alice-checking", CategoryID: "streaming",
		Amount: money.New(-1000, "USD"), Cadence: domain.CadenceMonthly, NextDue: a.clock(),
	}); err != nil {
		t.Fatal(err)
	}

	preview, targetID, err := a.PriceCreepBudgetImpactTarget("netflix", 1500)
	if err != nil {
		t.Fatal(err)
	}
	if targetID != "z-streaming" || preview.BudgetName != "Streaming" {
		t.Fatalf("preview target=%q impact=%+v; want Streaming/z-streaming", targetID, preview)
	}
}
