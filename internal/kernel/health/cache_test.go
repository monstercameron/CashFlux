// SPDX-License-Identifier: MIT

package health

import (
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

func TestHealthPageCacheDepsAndInvalidation(t *testing.T) {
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
		domain.Account{ID: "card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: u(-1200_00), MinPayment: u(50_00), CreditLimit: u(5000_00), InterestRateAPR: domain.APR(19.99), DueDayOfMonth: 15},
	)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "b-food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: u(400_00)})
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "rent", Label: "Rent", AccountID: "chk", Amount: u(-1500_00), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)},
		domain.Recurring{ID: "rec-card", Label: "Card", AccountID: "chk", Amount: u(-50_00), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), Autopost: true},
	)
	var txns []domain.Transaction
	for m := -8; m <= 0; m++ {
		day := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC).AddDate(0, m, 0)
		txns = append(txns,
			domain.Transaction{ID: "in-" + day.Format("200601"), AccountID: "chk", Date: day, Amount: u(4000_00)},
			domain.Transaction{ID: "fd-" + day.Format("200601"), AccountID: "chk", CategoryID: "food", Date: day.AddDate(0, 0, 5), Amount: u(-500_00)},
		)
	}
	kerneltest.Seed(t, f, kernel.Transactions, txns...)

	// 1. CheckCachedDeps verifies every table read inside cachedPage is declared.
	first, calls, err := kernel.CheckCachedDeps(t.Context(), f.Kernel, func(r kernel.Reader) (Page, error) {
		return cachedPage(r, now, func() (Page, error) { return buildPage(r, now) })
	})
	if err != nil {
		t.Fatalf("CheckCachedDeps miss: %v", err)
	}
	if len(calls) != 1 || calls[0].Name != "health.page" || calls[0].Hit || len(calls[0].Missing) != 0 {
		t.Fatalf("unexpected miss calls: %+v", calls)
	}
	if !slices.Contains(calls[0].Read, kernel.History.Table()) {
		t.Fatalf("health.page CheckCachedDeps did not exercise lazy History read (read=%v)", calls[0].Read)
	}
	// Warm hit returns an equal, detached copy.
	second, calls, err := kernel.CheckCachedDeps(t.Context(), f.Kernel, func(r kernel.Reader) (Page, error) {
		return cachedPage(r, now, func() (Page, error) { return buildPage(r, now) })
	})
	if err != nil {
		t.Fatalf("CheckCachedDeps hit: %v", err)
	}
	if len(calls) != 1 || !calls[0].Hit {
		t.Fatalf("expected cache hit, got %+v", calls)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("cached page differs from fresh build")
	}
	// Mutating the returned copy must not pollute the cached entry.
	second.Factors[0].Points = -999
	if second.Score != nil {
		second.Score.Points = -1
	}
	api := New(f.Kernel)
	clean, err := api.Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if clean.Factors[0].Points == -999 || (clean.Score != nil && clean.Score.Points == -1) {
		t.Fatalf("mutating returned Page altered cached copy")
	}

	// 2. A change invalidates the cache, and Undo restores the prior answer.
	receipt, err := f.Do(t.Context(), kernel.Command{Name: "test.spend", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Create(tx, kernel.Transactions, domain.Transaction{
			ID: "big-spend", AccountID: "chk", CategoryID: "food", Date: now, Amount: u(-4000_00),
		})
	}})
	if err != nil {
		t.Fatal(err)
	}
	afterSpend, err := api.Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if afterSpend.Reserve == nil || clean.Reserve == nil || afterSpend.Reserve.Cash == clean.Reserve.Cash {
		t.Fatalf("cache did not notice new transaction: before=%+v after=%+v", clean.Reserve, afterSpend.Reserve)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	afterUndo, err := api.Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(afterUndo, clean) {
		t.Fatalf("cache did not restore after undo")
	}

	// 3. Changing member/role (viewer) updates CanEdit without reusing another actor's entry.
	f.Identity.Become(domain.RoleViewer)
	viewerPage, err := api.Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if viewerPage.CanEdit {
		t.Fatalf("viewer page should have CanEdit=false")
	}
	if !clean.CanEdit {
		t.Fatalf("owner page should have CanEdit=true")
	}
	// 4. Advancing the clock to the next day misses the previous day's cache entry.
	f.Clock.Set(now.AddDate(0, 0, 1))
	nextDay, err := api.Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !nextDay.Today.Equal(now.AddDate(0, 0, 1).Truncate(24 * time.Hour)) {
		t.Fatalf("cache did not advance on new day: got %v", nextDay.Today)
	}
}
