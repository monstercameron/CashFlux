// SPDX-License-Identifier: MIT

package rules

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	engine "github.com/monstercameron/CashFlux/internal/rules"
)

func TestTryPastCacheDepsInvalidationAndParity(t *testing.T) {
	f := kerneltest.New(t)
	now := time.Date(2026, time.March, 18, 12, 0, 0, 0, time.UTC)
	today := time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)
	f.Clock.Set(now)

	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	eur := func(minor int64) money.Money { return money.New(minor, "EUR") }
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"})
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Currency: "USD"},
		domain.Account{ID: "sav", Name: "Savings", Currency: "USD"},
		domain.Account{ID: "old", Name: "Archived", Currency: "EUR", Archived: true},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "travel", Name: "Travel", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Rules,
		engine.Rule{ID: "r-shop", Match: "Shop", SetCategoryID: "food", SetTags: []string{"daily"}, Order: 0},
		engine.Rule{ID: "r-euro", Match: "Cafe", SetCategoryID: "travel", Order: 1},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "t-plain", AccountID: "chk", Date: today.AddDate(0, 0, -2), Payee: "Shop 1", Amount: usd(-1500)},
		domain.Transaction{ID: "t-refund", AccountID: "chk", Date: today.AddDate(0, 0, -3), Payee: "Shop 1", Amount: usd(500)},
		domain.Transaction{ID: "t-split", AccountID: "chk", Date: today.AddDate(0, 0, -4), Payee: "Shop 1", Amount: usd(-2000),
			Splits: []domain.CategorySplit{{CategoryID: "food", Amount: usd(-1000)}, {CategoryID: "travel", Amount: usd(-1000)}}},
		domain.Transaction{ID: "t-xfer", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "x1", Date: today.AddDate(0, 0, -5), Payee: "Shop 1", Amount: usd(-1000)},
		domain.Transaction{ID: "t-xfer-in", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "x1", Date: today.AddDate(0, 0, -5), Payee: "Shop 1", Amount: usd(1000)},
		domain.Transaction{ID: "t-eur", AccountID: "old", Date: today.AddDate(0, 0, -6), Payee: "Cafe Paris", Amount: eur(-800)},
		domain.Transaction{ID: "t-old", AccountID: "chk", Date: today.AddDate(-2, 0, 0), Payee: "Shop 1", Amount: usd(-900)},
	)

	past := Past{Since: LastTwelveMonths, How: Fill}
	first, calls, err := kernel.CheckCachedDeps(t.Context(), f.Kernel, func(r kernel.Reader) (PastTrial, error) {
		return tryPastCached(r, now, today, past)
	})
	if err != nil {
		t.Fatalf("CheckCachedDeps miss: %v", err)
	}
	if len(calls) != 1 || calls[0].Name != "rules.tryPast" || calls[0].Hit || len(calls[0].Missing) != 0 {
		t.Fatalf("unexpected miss calls: %+v", calls)
	}
	// Plain, refund, and archived-EUR match; split, transfer, and 2-year-old are excluded.
	if first.Changes != 3 || len(first.List) != 3 {
		t.Fatalf("Changes = %d (len=%d), want 3: %+v", first.Changes, len(first.List), first.List)
	}
	if first.List[0].Transaction.ID != "t-plain" || first.List[1].Transaction.ID != "t-refund" || first.List[2].Transaction.ID != "t-eur" {
		t.Fatalf("unexpected order: %+v", first.List)
	}

	// Warm hit returns an equal, detached copy.
	second, calls, err := kernel.CheckCachedDeps(t.Context(), f.Kernel, func(r kernel.Reader) (PastTrial, error) {
		return tryPastCached(r, now, today, past)
	})
	if err != nil {
		t.Fatalf("CheckCachedDeps hit: %v", err)
	}
	if len(calls) != 1 || !calls[0].Hit {
		t.Fatalf("expected cache hit, got %+v", calls)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("cached trial differs from fresh build")
	}
	second.List[0].Does.Tags[0] = "mutated"
	api := New(f.Kernel)
	clean, err := api.TryPast(t.Context(), past)
	if err != nil {
		t.Fatal(err)
	}
	if clean.List[0].Does.Tags[0] == "mutated" {
		t.Fatalf("mutating returned PastTrial altered cached copy")
	}

	// Change invalidates cache, and Undo restores it.
	receipt, err := f.Do(t.Context(), kernel.Command{Name: "test.addTxn", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Create(tx, kernel.Transactions, domain.Transaction{
			ID: "t-new", AccountID: "chk", Date: today, Payee: "Shop 2", Amount: usd(-1200),
		})
	}})
	if err != nil {
		t.Fatal(err)
	}
	afterAdd, err := api.TryPast(t.Context(), past)
	if err != nil {
		t.Fatal(err)
	}
	if afterAdd.Changes != 4 {
		t.Fatalf("Changes after add = %d, want 4", afterAdd.Changes)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	afterUndo, err := api.TryPast(t.Context(), past)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(afterUndo, clean) {
		t.Fatalf("after undo differs from before: got %+v want %+v", afterUndo, clean)
	}

	// Changing member/role stays consistent.
	f.Identity.Become(domain.RoleViewer)
	viewerTrial, err := api.TryPast(t.Context(), past)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(viewerTrial, clean) {
		t.Fatalf("viewer trial differs from owner trial")
	}

	// Advancing the clock to the next year drops older transactions outside LastTwelveMonths.
	f.Clock.Set(now.AddDate(2, 0, 0))
	later, err := api.TryPast(t.Context(), past)
	if err != nil {
		t.Fatal(err)
	}
	if later.Changes != 0 {
		t.Fatalf("later Changes = %d, want 0", later.Changes)
	}
}

func TestTryPastCacheDistinguishesSameDayOffsetChanges(t *testing.T) {
	f := kerneltest.New(t)
	anonWest := time.FixedZone("", -5*3600)
	anonEast := time.FixedZone("", +5*3600)

	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
	})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{
		ID: "food", Name: "Food", Kind: domain.KindExpense,
	})
	kerneltest.Seed(t, f, kernel.Rules, engine.Rule{
		ID: "r1", Match: "market", SetCategoryID: "food", Order: 0,
	})
	// At 2025-03-31 23:00 UTC on today 2026-03-03 (LastTwelveMonths starts on 2025-04-01):
	// - In anonWest (UTC-5): RecordedDay is 2025-03-31 (excluded -> 0 matches).
	// - In anonEast (UTC+5): RecordedDay is 2025-04-01 (included -> 1 match).
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "tx-tz", AccountID: "chk", Payee: "Market", Desc: "Market",
		Date:   time.Date(2025, time.March, 31, 23, 0, 0, 0, time.UTC),
		Amount: money.New(-500, "USD"),
	})

	api := New(f.Kernel)
	past := Past{Since: LastTwelveMonths, How: Fill}
	f.Clock.Set(time.Date(2026, time.March, 3, 12, 0, 0, 0, anonWest))
	west, err := api.TryPast(t.Context(), past)
	if err != nil {
		t.Fatal(err)
	}
	if west.Changes != 0 {
		t.Fatalf("west TryPast Changes = %d, want 0", west.Changes)
	}

	f.Clock.Set(time.Date(2026, time.March, 3, 12, 0, 0, 0, anonEast))
	east, err := api.TryPast(t.Context(), past)
	if err != nil {
		t.Fatal(err)
	}
	if east.Changes != 1 || len(east.List) != 1 || east.List[0].Transaction.ID != "tx-tz" {
		t.Fatalf("east TryPast = %+v, want 1 match (tx-tz)", east)
	}
}
