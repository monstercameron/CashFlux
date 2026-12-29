// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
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

func TestCarryReleasePass4_WeeklyCoverWeek1ThenDeleteWeek2(t *testing.T) {
	for _, tc := range []struct {
		name string
		from string
		to   string
	}{
		{"cover food to fun then delete fun", "food", "fun"},
		{"cover fun to food then delete fun", "fun", "food"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dec2 := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
			dec10 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
			f := kerneltest.New(t)
			f.Clock.Set(dec2)
			api := budgets.New(f.Kernel)
			kerneltest.Seed(t, f, kernel.Categories,
				domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
				domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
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
			for _, id := range []string{"food", "fun"} {
				if _, err := api.Add(t.Context(), budgets.Draft{
					ID: id, Name: id, CategoryIDs: []string{id}, OwnerID: budgets.Shared,
					Period: budgets.Weekly, Amount: usd(300_00), Day: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
					CarryOver: true,
				}); err != nil {
					t.Fatal(err)
				}
			}
			fmTo, err := api.Form(t.Context(), tc.to, dec2)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := api.Cover(t.Context(), budgets.Cover{
				Day: dec2,
				Moves: []budgets.Move{{
					ToID:  tc.to,
					Stamp: fmTo.Stamp,
					From:  map[string]money.Money{tc.from: usd(50_00)},
				}},
			}); err != nil {
				t.Fatal(err)
			}
			f.Clock.Set(dec10)
			decV := carryMonthView(2026, 12, "")
			st, err := kernel.Query(t.Context(), f.Kernel, kernel.Settings)
			if err != nil {
				t.Fatal(err)
			}
			rates := st.RatesIn("USD")
			before := page(t, api, decV)
			beforeAll := allJobsBase(t, before, rates)

			fm, err := api.Form(t.Context(), "fun", dec10)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := api.Remove(t.Context(), "fun", fm.Stamp); err != nil {
				t.Fatal(err)
			}
			after := page(t, api, decV)
			afterAll := allJobsBase(t, after, rates)
			if afterAll != beforeAll {
				t.Errorf("ALL changed: before=%v after=%v (CarriedIn=%v)", beforeAll, afterAll, after.CarriedIn.Amount)
			}
		})
	}
}

func TestCarryReleasePass4_WeeklyStopResumeStopSameMonth(t *testing.T) {
	dec10 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	dec17 := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	dec24 := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

	f, api, _ := seedCarryHouse(t, dec10, budgets.ZeroBased, true, true, 100_00, "USD", budgets.Weekly)
	decV := carryMonthView(2026, 12, "")

	// Dec 10 (week Dec 6-12): stop carry -> releases $1,400.
	fm, err := api.Form(t.Context(), "fun", dec10)
	if err != nil {
		t.Fatal(err)
	}
	fm.Draft.CarryOver = false
	if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
		t.Fatal(err)
	}

	// Dec 17 (week Dec 13-19): resume carry (fresh run starting Dec 13).
	f.Clock.Set(dec17)
	fm, err = api.Form(t.Context(), "fun", dec17)
	if err != nil {
		t.Fatal(err)
	}
	fm.Draft.CarryOver = true
	if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
		t.Fatal(err)
	}

	// Dec 24 (week Dec 20-26): week Dec 13-19 carries $300 into week Dec 20-26.
	// Released pool from week-2 stop must remain $1,400 (not $1,100).
	f.Clock.Set(dec24)
	pBefore := page(t, api, decV)
	if pBefore.CarriedIn.Amount != usd(1400_00) {
		t.Errorf("Dec 24 while carrying again: CarriedIn = %v, want $1,400.00", pBefore.CarriedIn.Amount)
	}

	// Turn carry off a second time in the same month: pool must become $1,700 ($1,400 + $300).
	fm, err = api.Form(t.Context(), "fun", dec24)
	if err != nil {
		t.Fatal(err)
	}
	fm.Draft.CarryOver = false
	if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
		t.Fatal(err)
	}
	pAfter := page(t, api, decV)
	if pAfter.CarriedIn.Amount != usd(1700_00) {
		t.Errorf("Dec 24 after 2nd stop: CarriedIn = %v, want $1,700.00", pAfter.CarriedIn.Amount)
	}
}

func TestCarryReleasePass4_BackdatedPriorMonthAndFutureStop(t *testing.T) {
	dec10 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	dec12 := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	dec15 := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	jan1 := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	jan5 := time.Date(2027, 1, 5, 12, 0, 0, 0, time.UTC)

	for _, tc := range []struct {
		name   string
		remove bool
	}{
		{"delete then backdated Nov spend", true},
		{"stop carry then backdated Nov spend", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, api, _ := seedCarryHouse(t, dec10, budgets.ZeroBased, true, true, 100_00, "USD", budgets.Monthly)
			fm, err := api.Form(t.Context(), "fun", dec10)
			if err != nil {
				t.Fatal(err)
			}
			if tc.remove {
				if _, err := api.Remove(t.Context(), "fun", fm.Stamp); err != nil {
					t.Fatal(err)
				}
			} else {
				fm.Draft.CarryOver = false
				if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
					t.Fatal(err)
				}
			}
			f.Clock.Set(dec12)
			kerneltest.Seed(t, f, kernel.Transactions,
				domain.Transaction{ID: "nov-late", AccountID: "chk", CategoryID: "fun", Date: time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC), Amount: usd(-50_00)},
			)
			dec := page(t, api, carryMonthView(2026, 12, ""))
			if dec.CarriedIn.Amount != usd(150_00) {
				t.Errorf("Dec CarriedIn = %v, want $150.00 after late Nov $50 spend", dec.CarriedIn.Amount)
			}
		})
	}

	t.Run("stop carry while viewing future month reflects later Dec spending", func(t *testing.T) {
		f, api, _ := seedCarryHouse(t, dec10, budgets.ZeroBased, true, true, 0, "USD", budgets.Monthly)
		fm, err := api.Form(t.Context(), "fun", jan1)
		if err != nil {
			t.Fatal(err)
		}
		fm.Draft.CarryOver = false
		if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
			t.Fatal(err)
		}
		f.Clock.Set(dec15)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "dec-spend", AccountID: "chk", CategoryID: "fun", Date: dec15, Amount: usd(-100_00)},
		)
		f.Clock.Set(jan5)
		jan := page(t, api, carryMonthView(2027, 1, ""))
		// Nov ($300) + Dec ($300 - $100) = $500 left entering Jan 2027.
		if jan.CarriedIn.Amount != usd(500_00) {
			t.Errorf("Jan CarriedIn = %v, want $500.00 after Dec $100 spend", jan.CarriedIn.Amount)
		}
	})
}
