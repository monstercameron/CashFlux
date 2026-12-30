// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Budgets ("Your plan" -> Goals), Home (Spendable.Goals), Goals (Opening.Amount + Opening.Debts),
// and Allocate (ConcernGoals) must all agree on what active goals ask for this month.
func TestBudgetsHomeGoalsAllocateAgreeOnGoalNeeds(t *testing.T) {
	ctx := t.Context()
	dec27 := time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC)
	db, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	clock, owner := new(kerneltest.Clock), new(kerneltest.Identity)
	clock.Set(dec27)
	owner.Become(domain.RoleOwner)
	k, err := kernel.New(kernel.Config{Storage: storage{db}, Clock: clock, Identity: owner, Reactions: reactions(), Invariants: invariants()})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Load(store.SampleDatasetAt(k.Today())); err != nil {
		t.Fatal(err)
	}

	home, err := dashboard.New(k).Page(ctx, dashboard.View{})
	if err != nil {
		t.Fatalf("Dashboard.Page: %v", err)
	}
	gPage, err := goals.New(k).Page(ctx, goals.View{})
	if err != nil {
		t.Fatalf("Goals.Page: %v", err)
	}
	goalsTotal, err := gPage.Opening.Amount.Amount.Add(gPage.Opening.Debts.Amount)
	if err != nil {
		t.Fatalf("Goals sum: %v", err)
	}
	aPlan, err := allocation.New(k).Plan(ctx, allocation.Ask{})
	if err != nil {
		t.Fatalf("Allocation.Plan: %v", err)
	}
	if aPlan.Concern == nil || aPlan.Concern.Kind != allocation.ConcernGoals {
		t.Fatalf("Allocation.Plan concern = %+v, want ConcernGoals", aPlan.Concern)
	}
	bPage, err := budgets.New(k).Page(ctx, budgets.View{
		From: time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC),
		To:   time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("Budgets.Page: %v", err)
	}

	want := money.New(364644, "USD")
	if home.Spendable.Goals.Amount != want {
		t.Errorf("Home Spendable.Goals = %v, want %v", home.Spendable.Goals.Amount, want)
	}
	if goalsTotal != want {
		t.Errorf("Goals Opening Amount+Debts = %v (%v + %v), want %v", goalsTotal, gPage.Opening.Amount.Amount, gPage.Opening.Debts.Amount, want)
	}
	if aPlan.Concern.Amount != want {
		t.Errorf("Allocate ConcernGoals = %v, want %v", aPlan.Concern.Amount, want)
	}
	if bPage.Goals.Amount != want {
		t.Errorf("Budgets Page.Goals = %v, want %v (must agree with Home, Goals, and Allocate)", bPage.Goals.Amount, want)
	}
}
