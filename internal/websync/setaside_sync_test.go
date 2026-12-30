// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestSetAsideGoalConcurrentOfflinePayoffVsCharge(t *testing.T) {
	ctx := t.Context()
	ptr := func(m money.Money) *money.Money { return &m }
	pausedForever := time.Date(2200, 12, 31, 0, 0, 0, 0, time.UTC)

	setupCardSync := func(t *testing.T, name string) (*r2Device, *r2Device, *apphost.Host, *apphost.Host, *time.Time) {
		a, b, ha, hb, clock := f10SetupTwoDevices(t, ctx, name, f10Day(6, 15).Add(12*time.Hour))
		visa := domain.Account{
			ID: "card", Name: "Visa", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
			LiabilitySign: domain.LiabilityNegativeOwed,
			OwnerID:       domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD",
			OpeningBalance: f10USD(-2000_00), BalanceAsOf: f10Day(1, 1),
			DueDayOfMonth: 15, MinPayment: f10USD(50_00),
		}
		if _, err := ha.Kernel.Do(ctx, kernel.Command{Name: "test.debt", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			if err := kernel.Create(tx, kernel.Accounts, visa); err != nil {
				return err
			}
			return kernel.Create(tx, kernel.Categories, domain.Category{ID: "travel", Name: "Travel", Kind: domain.KindExpense})
		}}); err != nil {
			t.Fatal(err)
		}
		if _, err := ha.Recurring.Add(ctx, recurring.Draft{
			ID: "yr-debt", Name: "Debt Paydown", Amount: f10USD(-1200_00),
			Cadence: domain.CadenceYearly, NextDue: f10Day(6, 15),
			AccountID: "chk", PaysAccountID: visa.ID, CategoryID: "food", SetAside: true,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := ha.Kernel.Do(ctx, kernel.Command{Name: "test.saved", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			g, ok, err := kernel.Get(tx, kernel.Goals, "set-aside-yr-debt")
			if err != nil || !ok {
				t.Fatalf("missing goal: ok=%v err=%v", ok, err)
			}
			g.CurrentAmount = f10USD(300_00)
			return kernel.Put(tx, kernel.Goals, g)
		}}); err != nil {
			t.Fatal(err)
		}
		f10SyncBoth(t, ctx, a, b)
		return a, b, ha, hb, clock
	}

	syncBoth := func(t *testing.T, a, b *r2Device) {
		t.Helper()
		for range 3 {
			for _, dev := range []*r2Device{a, b} {
				if err := dev.keeper.Save(ctx); err != nil {
					t.Fatal(err)
				}
				if err := dev.syncer.SyncNow(ctx); err != nil {
					t.Fatalf("SyncNow: %v", err)
				}
				st, err := dev.syncer.SyncStatus(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if st.State == settings.SyncConflict {
					c, err := dev.syncer.Conflict(ctx)
					if err != nil {
						t.Fatal(err)
					}
					if err := dev.syncer.Resolve(ctx, c.ID, settings.ResolveCombine); err != nil {
						t.Fatalf("ResolveCombine: %v", err)
					}
				}
			}
		}
	}

	checkGoal := func(t *testing.T, h *apphost.Host, dev string, today time.Time, wantPaused bool, wantTarget time.Time, wantNeeds money.Money, step string) {
		t.Helper()
		gs, err := kernel.Query(ctx, h.Kernel, func(r kernel.Reader) ([]domain.Goal, error) {
			return kernel.List(r, kernel.Goals)
		})
		if err != nil {
			t.Fatal(err)
		}
		var g domain.Goal
		found := false
		for _, x := range gs {
			if x.ID == "set-aside-yr-debt" {
				g, found = x, true
			}
		}
		if !found {
			t.Fatalf("%s Device %s: set-aside-yr-debt missing", step, dev)
		}
		hh, err := kernel.Query(ctx, h.Kernel, kernel.Settings)
		if err != nil {
			t.Fatal(err)
		}
		gp, err := goalplan.Of(g, kernelread.Rates(hh), today)
		if err != nil {
			t.Fatal(err)
		}
		pg, err := h.Goals.Page(ctx, goals.View{})
		if err != nil {
			t.Fatal(err)
		}
		var standing goals.Standing
		for _, grp := range pg.Groups {
			for _, row := range grp.Rows {
				if row.ID == "set-aside-yr-debt" {
					standing = row.Standing
				}
			}
		}
		if g.CurrentAmount != f10USD(300_00) {
			t.Errorf("%s Device %s: CurrentAmount=%v, want $300.00", step, dev, g.CurrentAmount)
		}
		if wantPaused {
			if !g.PausedUntil.Equal(pausedForever) || !gp.Paused || !gp.Needs.IsZero() || standing != goals.Paused {
				t.Errorf("%s Device %s: want PAUSED ($0 need), got PausedUntil=%s Standing=%q Needs=%v",
					step, dev, g.PausedUntil.Format(time.DateOnly), standing, gp.Needs)
			}
			return
		}
		if !g.PausedUntil.IsZero() || gp.Paused || standing == goals.Paused || !g.TargetDate.Equal(wantTarget) || gp.Needs != wantNeeds {
			t.Errorf("%s Device %s: want ACTIVE Target=%s Needs=%v, got PausedUntil=%s Target=%s Standing=%q Needs=%v",
				step, dev, wantTarget.Format(time.DateOnly), wantNeeds,
				g.PausedUntil.Format(time.DateOnly), g.TargetDate.Format(time.DateOnly), standing, gp.Needs)
		}
	}

	t.Run("concurrent payoff vs charge resumes active goal on both devices", func(t *testing.T) {
		a, b, ha, hb, clock := setupCardSync(t, "p4-f3-payoff-vs-charge")

		// Device A offline pays off $2,000 Visa -> pauses goal locally.
		if _, err := ha.Accounts.Transfer(ctx, accounts.Transfer{
			ID: "tr-a", FromAccountID: "chk", ToAccountID: "card",
			Day: f10Day(6, 15), Amount: f10USD(2000_00),
		}); err != nil {
			t.Fatal(err)
		}
		// Device B offline adds $1,500 charge on Visa -> goal already active, untouched on B.
		*clock = f10Day(6, 16).Add(12 * time.Hour)
		if _, err := hb.Transactions.Add(ctx, transactions.Draft{
			ID: "chg-b", AccountID: "card", Day: f10Day(6, 16),
			Amount: ptr(f10USD(1500_00)), Payee: "Airline", CategoryID: "travel",
		}); err != nil {
			t.Fatal(err)
		}

		syncBoth(t, a, b)

		*clock = f10Day(7, 1).Add(12 * time.Hour)
		wantTarget := time.Date(2027, 6, 15, 0, 0, 0, 0, time.UTC)
		checkGoal(t, ha, "A", f10Day(7, 1), false, wantTarget, f10USD(75_00), "concurrent payoff + charge")
		checkGoal(t, hb, "B", f10Day(7, 1), false, wantTarget, f10USD(75_00), "concurrent payoff + charge")
	})

	t.Run("concurrent split payoff pauses goal on both devices", func(t *testing.T) {
		a, b, ha, hb, clock := setupCardSync(t, "p4-f3-split-payoff")

		// Device A and Device B each pay off half ($1,000) offline; neither pauses locally.
		if _, err := ha.Accounts.Transfer(ctx, accounts.Transfer{
			ID: "tr-a", FromAccountID: "chk", ToAccountID: "card",
			Day: f10Day(6, 15), Amount: f10USD(1000_00),
		}); err != nil {
			t.Fatal(err)
		}
		*clock = f10Day(6, 16).Add(12 * time.Hour)
		if _, err := hb.Accounts.Transfer(ctx, accounts.Transfer{
			ID: "tr-b", FromAccountID: "chk", ToAccountID: "card",
			Day: f10Day(6, 16), Amount: f10USD(1000_00),
		}); err != nil {
			t.Fatal(err)
		}

		syncBoth(t, a, b)

		*clock = f10Day(7, 1).Add(12 * time.Hour)
		checkGoal(t, ha, "A", f10Day(7, 1), true, time.Time{}, f10USD(0), "concurrent split payoff")
		checkGoal(t, hb, "B", f10Day(7, 1), true, time.Time{}, f10USD(0), "concurrent split payoff")
	})
}
