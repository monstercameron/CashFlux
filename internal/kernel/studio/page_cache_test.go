// SPDX-License-Identifier: MIT

package studio

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func TestOpenWallAndPageCache(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	today := dateutil.CalendarDayUTC(f.Today())
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "a1", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(100_000, "USD")},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "t1", AccountID: "a1", Payee: "Job", Date: today.AddDate(0, 0, -1), Amount: money.New(50_000, "USD")},
	)
	svc := New(f.Kernel, Deeds{}).(service)
	ctx := t.Context()
	if _, err := svc.AddTile(ctx, Draft{ID: "us:fig", Title: "Net Worth", Kind: Figure, Width: Half, Time: ThisMonth, Lines: []Line{{Formula: "net_worth"}}}); err != nil {
		t.Fatal(err)
	}

	// Verify OpenWall hits match uncached pageWithShown and Page shares the same cache entry.
	open1, err := svc.OpenWall(ctx, TilesQuery{})
	if err != nil {
		t.Fatal(err)
	}
	page1, err := svc.Page(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(open1.Page, page1) {
		t.Fatalf("Page mismatch:\n  open: %+v\n  page: %+v", open1.Page, page1)
	}

	// Prove caller mutation on both OpenWall and Page cannot corrupt cached data.
	origTitle := open1.Page.Tiles[0].Title
	origVal := *open1.Page.Tiles[0].Value
	origLineVal := open1.Shown["us:fig"].Lines[0].Value
	open1.Page.Tiles[0].Title = "MUTATED"
	open1.Page.Tiles[0].Value.Money.Amount = -999
	open1.Shown["us:fig"].Lines[0].Value.Money.Amount = -999
	open1.Shown["injected"] = Shown{ID: "injected"}

	open2, err := svc.OpenWall(ctx, TilesQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if open2.Page.Tiles[0].Title != origTitle || *open2.Page.Tiles[0].Value != origVal {
		t.Fatalf("cached Page was mutated: %+v", open2.Page.Tiles[0])
	}
	if open2.Shown["us:fig"].Lines[0].Value != origLineVal {
		t.Fatalf("cached Shown was mutated: %+v", open2.Shown["us:fig"].Lines[0])
	}
	if _, leaked := open2.Shown["injected"]; leaked {
		t.Fatalf("cached Shown map was mutated")
	}

	// Verify cache hit skips recomputing pageWithShown (built == nil on hit).
	if _, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (int, error) {
		_, built, err := cachedPageWithShown(r, f.Kernel.Now())
		if err != nil {
			return 0, err
		}
		if built != nil {
			t.Fatalf("expected cache hit with built == nil")
		}
		return 0, nil
	}); err != nil {
		t.Fatal(err)
	}

	// Changing a dependency table (transactions) invalidates the cache and updates the value.
	if _, err := f.Kernel.Do(ctx, kernel.Command{Name: "test.addTxn", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Transactions, domain.Transaction{
			ID: "t2", AccountID: "a1", Payee: "Bonus", Date: today, Amount: money.New(25_000, "USD"),
		})
	}}); err != nil {
		t.Fatal(err)
	}
	open3, err := svc.OpenWall(ctx, TilesQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if open3.Page.Tiles[0].Value.Money.Amount != origVal.Money.Amount+25_000 {
		t.Fatalf("after txn write: got %d, want %d", open3.Page.Tiles[0].Value.Money.Amount, origVal.Money.Amount+25_000)
	}

	// Changing the calendar day invalidates the cache.
	f.Clock.Set(today.AddDate(0, 0, 1))
	if _, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (int, error) {
		_, built, err := cachedPageWithShown(r, f.Kernel.Now())
		if err != nil {
			return 0, err
		}
		if built == nil {
			t.Fatalf("expected cache miss on day change")
		}
		return 0, nil
	}); err != nil {
		t.Fatal(err)
	}

	// Changing Actor resets CanEdit outside the cached entry and misses cache for the new Actor.
	f.Identity.Become(domain.RoleViewer)
	viewerPage, err := svc.Page(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if viewerPage.CanEdit {
		t.Fatalf("viewer Page should have CanEdit=false")
	}
	// Switching back to owner must report CanEdit=true.
	f.Identity.Become(domain.RoleOwner)
	ownerPage, err := svc.Page(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !ownerPage.CanEdit {
		t.Fatalf("owner Page should have CanEdit=true")
	}
}
