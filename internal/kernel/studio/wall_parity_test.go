// SPDX-License-Identifier: MIT

package studio

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

// TestShowTilesAndTilesWallParity verifies that:
// 1. ShowTiles matches per-tile Tile() output across all tiles (including damaged/unread and missing IDs).
// 2. Tiles(Values: false) using made.Read only matches the full ask()-based path.
func TestShowTilesAndTilesWallParity(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	f.Store.Write(t, "settings", "app", settings.Settings{
		BaseCurrency: "USD",
		FXRates:      currency.Quotes(map[string]float64{"EUR": 1.1}),
	})
	today := dateutil.CalendarDayUTC(f.Today())
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "a1", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(100_000, "USD")},
		domain.Account{ID: "a2", Name: "Euro", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "EUR", OpeningBalance: money.New(50_000, "EUR")},
		domain.Account{ID: "a3", Name: "NoRate", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "CHF", OpeningBalance: money.New(20_000, "CHF")},
		domain.Account{ID: "a4", Name: "Old", Class: domain.ClassAsset, Type: domain.TypeCash, Currency: "USD", Archived: true},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
		domain.Category{ID: "pay", Name: "Pay", Kind: domain.KindIncome},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "t1", AccountID: "a1", CategoryID: "pay", Payee: "Job", Date: today.AddDate(0, 0, -5), Amount: money.New(200_000, "USD")},
		domain.Transaction{ID: "t2", AccountID: "a1", CategoryID: "food", Payee: "Shop", Date: today.AddDate(0, 0, -2), Amount: money.New(-40_000, "USD")},
		domain.Transaction{ID: "t3", AccountID: "a1", CategoryID: "food", Payee: "Refund", Date: today.AddDate(0, 0, -2), Amount: money.New(10_000, "USD")},
		domain.Transaction{ID: "t4", AccountID: "a2", CategoryID: "food", Payee: "Cafe", Date: today.AddDate(0, 0, 5), Amount: money.New(-5_000, "EUR")}, // future date
		domain.Transaction{ID: "t5", AccountID: "a3", CategoryID: "food", Payee: "Zurich", Date: today.AddDate(0, 0, -1), Amount: money.New(-3_000, "CHF")},
		domain.Transaction{ID: "t6", AccountID: "a1", Payee: "Split", Date: today.AddDate(0, 0, -3), Amount: money.New(-6_000, "USD"),
			Splits: []domain.CategorySplit{{CategoryID: "food", Amount: money.New(-4_000, "USD")}, {CategoryID: "fun", Amount: money.New(-2_000, "USD")}}},
	)
	// Add a damaged tile placement matching TestADamagedTileCanOnlyBeDeleted.
	kerneltest.Seed(t, f, kernel.Placements, domain.Placement{
		ID:      "us:odd",
		Surface: tiles.Surface,
		Spec:    domain.WidgetSpec{Title: "Odd", Graph: json.RawMessage(`{"lines":5}`)},
	})

	// Add a broken-formula tile directly in the store to exercise error paths.
	kerneltest.Seed(t, f, kernel.Placements, domain.Placement{
		ID:      "us:bad",
		Surface: tiles.Surface,
		Spec:    domain.WidgetSpec{ID: "us:bad", Title: "Broken", Kind: domain.KindKPI, Scalar: &domain.ScalarBind{Expr: "no_such_figure"}},
	})

	svc := service{k: f.Kernel}
	drafts := []Draft{
		{ID: "us:fig", Title: "Net Worth", Kind: Figure, Width: Half, Time: ThisMonth, Lines: []Line{{Formula: "net_worth"}}},
		{ID: "us:list", Title: "Recent", Kind: Records, Width: Half, Time: AnyTime, List: List{Of: Transactions, Rows: 5}},
		{ID: "us:chart", Title: "Flow", Kind: Chart, Width: Half, Time: ThisMonth, Chart: ChartOf{Over: Flow, Months: 6}},
		{ID: "us:worth", Title: "Worth", Kind: Chart, Width: Half, Time: ThisMonth, Chart: ChartOf{Over: NetWorth, Months: 6}},
	}
	for _, d := range drafts {
		if _, err := svc.AddTile(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}

	// Compare ShowTiles vs individual Tile() calls.
	ids := []string{"us:fig", "us:list", "us:chart", "us:worth", "us:bad", "us:odd", "missing-id"}
	got, err := svc.ShowTiles(t.Context(), ids, View{})
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := got["missing-id"]; exists {
		t.Fatalf("missing-id should be omitted from ShowTiles")
	}
	for _, id := range ids[:len(ids)-1] {
		want, err := svc.Tile(t.Context(), id, View{})
		if err != nil {
			t.Fatalf("Tile(%s): %v", id, err)
		}
		if !reflect.DeepEqual(got[id], want) {
			t.Fatalf("ShowTiles[%s] mismatch:\ngot:  %+v\nwant: %+v", id, got[id], want)
		}
	}

	// Compare Tiles(Values: false) fast path vs full ask().
	for _, q := range []TilesQuery{{}, {Search: "net"}, {Kind: Chart}} {
		gotList, err := svc.Tiles(t.Context(), q)
		if err != nil {
			t.Fatal(err)
		}
		wantList, err := ask(t.Context(), svc, "", func(m *moment) (TileList, error) { return m.wall(q) })
		if err != nil {
			t.Fatal(err)
		}
		wantList.CanEdit = svc.k.Allows(kernel.EditRecords)
		if !reflect.DeepEqual(gotList, wantList) {
			t.Fatalf("Tiles(%+v) mismatch:\ngot:  %+v\nwant: %+v", q, gotList, wantList)
		}
	}
}
