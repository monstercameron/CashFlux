// SPDX-License-Identifier: MIT

package debt

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func TestDebtCacheDepsAndInvalidation(t *testing.T) {
	f := kerneltest.New(t)
	now := time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(now)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD"})
	}}); err != nil {
		t.Fatal(err)
	}
	u := func(minor int64) money.Money { return money.New(minor, "USD") }
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: u(5000_00)},
		domain.Account{ID: "card", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: u(-3000_00), MinPayment: u(100_00), CreditLimit: u(8000_00), InterestRateAPR: domain.APR(22.0), DueDayOfMonth: 15},
		domain.Account{ID: "loan", Name: "Car loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: u(-12000_00), MinPayment: u(350_00), InterestRateAPR: domain.APR(6.5), DueDayOfMonth: 5, OriginationDate: time.Date(2025, 1, 5, 0, 0, 0, 0, time.UTC)},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "t1", AccountID: "card", Date: now.AddDate(0, -1, 0), Amount: u(-200_00), Cleared: true},
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "rec-card", Label: "Visa", AccountID: "chk", Amount: u(-100_00), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), Autopost: true},
	)

	// 1. CheckCachedDeps on cold miss for both debt.snapshot and debt.pageBase.
	type pair struct {
		snap debtSnapshot
		base pageBaseCache
	}
	first, calls, err := kernel.CheckCachedDeps(t.Context(), f.Kernel, func(r kernel.Reader) (pair, error) {
		s, b, err := cachedPageBase(r, now)
		return pair{s, b}, err
	})
	if err != nil {
		t.Fatalf("CheckCachedDeps miss: %v", err)
	}
	if len(calls) < 2 {
		t.Fatalf("expected snapshot + pageBase calls, got %+v", calls)
	}
	seen := map[string]kernel.CheckedCall{}
	for _, c := range calls {
		seen[c.Name] = c
		if len(c.Missing) != 0 {
			t.Fatalf("undeclared deps on %s: %v", c.Name, c.Missing)
		}
	}
	for _, want := range []string{"debt.snapshot", "debt.pageBase"} {
		if _, ok := seen[want]; !ok {
			t.Fatalf("missing CheckCachedDeps call for %s: %+v", want, calls)
		}
	}
	if !slices.Contains(seen["debt.snapshot"].Read, kernel.History.Table()) {
		t.Fatalf("debt.snapshot CheckCachedDeps did not exercise lazy History read (read=%v)", seen["debt.snapshot"].Read)
	}

	// 2. Warm hit returns detached copies.
	second, calls, err := kernel.CheckCachedDeps(t.Context(), f.Kernel, func(r kernel.Reader) (pair, error) {
		s, b, err := cachedPageBase(r, now)
		return pair{s, b}, err
	})
	if err != nil {
		t.Fatalf("CheckCachedDeps hit: %v", err)
	}
	for _, c := range calls {
		if !c.Hit {
			t.Fatalf("expected cache hit on %s, got %+v", c.Name, c)
		}
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("cached result differs from fresh build")
	}
	second.snap.planned[0].Account.Name = "mutated"
	second.base.concerns = append(second.base.concerns, Concern{Debt: "fake"})

	api := New(f.Kernel)
	cleanPage, err := api.Page(t.Context(), View{})
	if err != nil {
		t.Fatal(err)
	}
	if cleanPage.Planned.Rows[0].Name == "mutated" {
		t.Fatalf("mutating snapshot copy polluted cache")
	}

	// 3. Mutation invalidates cache and Undo restores it.
	receipt, err := f.Do(t.Context(), kernel.Command{Name: "test.charge", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Create(tx, kernel.Transactions, domain.Transaction{
			ID: "big-charge", AccountID: "card", Date: now, Amount: u(-5000_00), Cleared: true,
		})
	}})
	if err != nil {
		t.Fatal(err)
	}
	afterCharge, err := api.Page(t.Context(), View{})
	if err != nil {
		t.Fatal(err)
	}
	if afterCharge.Planned.Total.Amount == cleanPage.Planned.Total.Amount {
		t.Fatalf("cache did not notice new transaction")
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	afterUndo, err := api.Page(t.Context(), View{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(afterUndo, cleanPage) {
		t.Fatalf("cache did not restore after undo")
	}

	// 4. Changing member/role updates CanEdit without reusing another actor's cache entry.
	f.Identity.Become(domain.RoleViewer)
	viewerFrame, err := api.Frame(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	viewerPage, err := api.Page(t.Context(), View{})
	if err != nil {
		t.Fatal(err)
	}
	if viewerFrame.CanEdit || viewerPage.CanEdit {
		t.Fatalf("viewer should have CanEdit=false")
	}
	if !cleanPage.CanEdit {
		t.Fatalf("owner should have CanEdit=true")
	}
}

func TestDebtPageYieldsAndCachesPlan(t *testing.T) {
	turns := 0
	f := kerneltest.New(t, func(cfg *kernel.Config) {
		cfg.GiveTurn = func(context.Context) error {
			turns++
			return nil
		}
	})
	now := time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(now)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD"})
	}}); err != nil {
		t.Fatal(err)
	}
	u := func(minor int64) money.Money { return money.New(minor, "USD") }
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "card", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: u(-3000_00), MinPayment: u(100_00), CreditLimit: u(8000_00), InterestRateAPR: domain.APR(22.0), DueDayOfMonth: 15},
		domain.Account{ID: "loan", Name: "Car loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: u(-12000_00), MinPayment: u(350_00), InterestRateAPR: domain.APR(6.5), DueDayOfMonth: 5, OriginationDate: time.Date(2025, 1, 5, 0, 0, 0, 0, time.UTC)},
	)
	api := New(f.Kernel)
	first, err := api.Page(t.Context(), View{})
	if err != nil {
		t.Fatal(err)
	}
	if turns == 0 {
		t.Fatalf("cold debt.Page did not yield via kernel.Turn")
	}
	if first.Plan == nil || len(first.Plan.Stops) == 0 || len(first.Plan.Stops[0].Road.Days) == 0 {
		t.Fatalf("expected Plan with stops and road, got %+v", first.Plan)
	}
	savedDay := first.Plan.Stops[0].Road.Days[0]
	first.Plan.Stops[0].Road.Days[0] = time.Time{}

	turns = 0
	second, err := api.Page(t.Context(), View{})
	if err != nil {
		t.Fatal(err)
	}
	if turns != 0 {
		t.Fatalf("warm debt.Page yielded %d times, want 0 on cache hit", turns)
	}
	if !second.Plan.Stops[0].Road.Days[0].Equal(savedDay) {
		t.Fatalf("mutating returned Plan polluted cache: got %v, want %v", second.Plan.Stops[0].Road.Days[0], savedDay)
	}
}
