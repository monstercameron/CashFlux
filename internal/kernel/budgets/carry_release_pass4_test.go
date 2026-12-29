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

func TestCarryReleasePass4_SavingBudgetDoesNotLeakCarry(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	f := kerneltest.New(t)
	f.Clock.Set(now)
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "save", Name: "Emergency", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, Scope: domain.ScopeShared, OpeningBalance: usd(50_000_00)},
	)
	if _, err := api.SetMethod(t.Context(), budgets.ZeroBased); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetIncome(t.Context(), budgets.Income{Kind: budgets.FixedIncome, Fixed: usd(2000_00)}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetPoolLeftover(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Add(t.Context(), budgets.Draft{
		ID: "save", Name: "Emergency", CategoryIDs: []string{"save"}, OwnerID: budgets.Shared,
		Period: budgets.Monthly, Amount: usd(300_00), Day: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		CarryOver: true, Saving: true,
	}); err != nil {
		t.Fatal(err)
	}

	decV := carryMonthView(2026, 12, "")
	before := page(t, api, decV)
	if before.Unassigned == nil || *before.Unassigned != usd(1700_00) || before.Saved.Amount != usd(300_00) || !before.CarriedIn.Amount.IsZero() {
		t.Fatalf("before: Unassigned=%v Saved=%v CarriedIn=%v, want $1,700 / $300 / $0",
			before.Unassigned, before.Saved.Amount, before.CarriedIn.Amount)
	}

	// Stop carry on Dec 10: must not release saving carry into CarriedIn/Unassigned.
	fm, err := api.Form(t.Context(), "save", now)
	if err != nil {
		t.Fatal(err)
	}
	fm.Draft.CarryOver = false
	rec, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp})
	if err != nil {
		t.Fatal(err)
	}
	afterStop := page(t, api, decV)
	if !afterStop.CarriedIn.Amount.IsZero() || afterStop.Unassigned == nil || *afterStop.Unassigned != usd(1700_00) {
		t.Errorf("after stop carry: Unassigned=%v Saved=%v CarriedIn=%v, want $1,700 / $300 / $0",
			afterStop.Unassigned, afterStop.Saved.Amount, afterStop.CarriedIn.Amount)
	}

	// Undo, then delete on Dec 10: must not release saving carry into CarriedIn/Unassigned.
	if _, err := f.Undo(t.Context(), rec); err != nil {
		t.Fatal(err)
	}
	fm, err = api.Form(t.Context(), "save", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.Remove(t.Context(), "save", fm.Stamp); err != nil {
		t.Fatal(err)
	}
	afterDel := page(t, api, decV)
	if !afterDel.CarriedIn.Amount.IsZero() || afterDel.Unassigned == nil || *afterDel.Unassigned != usd(2000_00) {
		t.Errorf("after delete: Unassigned=%v Saved=%v CarriedIn=%v, want $2,000 / $0 / $0",
			afterDel.Unassigned, afterDel.Saved.Amount, afterDel.CarriedIn.Amount)
	}
}
