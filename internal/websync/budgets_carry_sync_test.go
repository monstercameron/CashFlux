// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestReleasedCarrySyncVsConcurrentPriorSpending verifies F3 across two offline devices:
// when Device A deletes a carrying budget in December while Device B enters a forgotten
// November expense, both devices recompute December's released carry to $150.00 after sync.
func TestReleasedCarrySyncVsConcurrentPriorSpending(t *testing.T) {
	ctx := t.Context()
	usd := func(m int64) money.Money { return money.New(m, "USD") }
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	ptr := func(m money.Money) *money.Money { return &m }

	clock := day(12, 10).Add(12 * time.Hour)
	srv := newR2ServerWay(t, false)
	a := bootR2Device(t, ctx, srv, "pass4-carry-a", r2BootOpts{setPasscode: true})
	a.app.SetClock(func() time.Time { return clock })
	a.signInAndStart(ctx, srv, "pass4-carry", true, "")
	b := bootR2Device(t, ctx, srv, "pass4-carry-b", r2BootOpts{setPasscode: true})
	b.app.SetClock(func() time.Time { return clock })
	b.signInAndStart(ctx, srv, "pass4-carry", false, r2ServerWorkspaceID(t, ctx, a))

	devA, devB := new(household.Memory), new(household.Memory)
	ha, err := apphost.New(a.app, apphost.Options{Device: devA, Observers: []kernel.Observer{a.keeper, a.syncer}})
	if err != nil {
		t.Fatal(err)
	}
	hb, err := apphost.New(b.app, apphost.Options{Device: devB, Observers: []kernel.Observer{b.keeper, b.syncer}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ha.Household.AddPerson(ctx, household.PersonDraft{ID: "ann", Name: "Ann", Role: domain.RoleOwner}); err != nil {
		t.Fatal(err)
	}
	_ = devA.Choose("ann")
	_ = devB.Choose("ann")
	if _, err := ha.Kernel.Do(ctx, kernel.Command{Name: "test.seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for _, c := range []domain.Category{
			{ID: "food", Name: "Food", Kind: domain.KindExpense},
			{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
		} {
			if err := kernel.Create(tx, kernel.Categories, c); err != nil {
				return err
			}
		}
		if err := kernel.Create(tx, kernel.Accounts, domain.Account{
			ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset,
			Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: usd(50_000_00),
		}); err != nil {
			return err
		}
		return kernel.Create(tx, kernel.Transactions, domain.Transaction{
			ID: "sep", AccountID: "chk", CategoryID: "food", Date: day(9, 5), Amount: usd(-1_00),
		})
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ha.Budgets.SetMethod(ctx, budgets.ZeroBased); err != nil {
		t.Fatal(err)
	}
	if _, err := ha.Budgets.SetIncome(ctx, budgets.Income{Kind: budgets.FixedIncome, Fixed: usd(2000_00)}); err != nil {
		t.Fatal(err)
	}
	if _, err := ha.Budgets.SetPoolLeftover(ctx, true); err != nil {
		t.Fatal(err)
	}
	if _, err := ha.Budgets.Add(ctx, budgets.Draft{
		ID: "fun", Name: "Fun", CategoryIDs: []string{"fun"}, OwnerID: budgets.Shared,
		Period: budgets.Monthly, Amount: usd(300_00), Day: day(11, 1), CarryOver: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ha.Transactions.Add(ctx, transactions.Draft{
		ID: "nov-1", AccountID: "chk", CategoryID: "fun", Day: day(11, 5), Amount: ptr(usd(100_00)), Payee: "Shop",
	}); err != nil {
		t.Fatal(err)
	}
	syncBoth := func() {
		for i, d := range []*r2Device{a, b, a, b} {
			if err := d.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			if err := d.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("sync step %d: %v", i, err)
			}
		}
	}
	syncBoth()

	// Offline: A deletes fun; B adds a forgotten Nov 28 receipt for $50.
	fm, err := ha.Budgets.Form(ctx, "fun", clock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ha.Budgets.Remove(ctx, "fun", fm.Stamp); err != nil {
		t.Fatal(err)
	}
	if _, err := hb.Transactions.Add(ctx, transactions.Draft{
		ID: "nov-2", AccountID: "chk", CategoryID: "fun", Day: day(11, 28), Amount: ptr(usd(50_00)), Payee: "Late",
	}); err != nil {
		t.Fatal(err)
	}
	syncBoth()

	for label, h := range map[string]*apphost.Host{"A": ha, "B": hb} {
		decPage, err := h.Budgets.Page(ctx, budgets.View{From: day(12, 1), To: day(12, 31)})
		if err != nil {
			t.Fatal(err)
		}
		if decPage.CarriedIn.Amount != usd(150_00) {
			t.Errorf("Device %s: Dec CarriedIn = %v, want $150.00", label, decPage.CarriedIn.Amount)
		}
	}
}
