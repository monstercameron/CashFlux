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

func TestOpenWallMatchesPageTilesAndShowTiles(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	f.Store.Write(t, "settings", "app", settings.Settings{
		BaseCurrency: "USD",
		FXRates:      currency.Quotes(map[string]float64{"EUR": 1.1}),
	})
	today := dateutil.CalendarDayUTC(f.Today())
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "a1", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(100_000, "USD")},
		domain.Account{ID: "a1b", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: money.New(25_000, "USD")},
		domain.Account{ID: "a2", Name: "Euro", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "EUR", OpeningBalance: money.New(50_000, "EUR")},
		domain.Account{ID: "a3", Name: "NoRate", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "CHF", OpeningBalance: money.New(20_000, "CHF")},
		domain.Account{ID: "a4", Name: "Old", Class: domain.ClassAsset, Type: domain.TypeCash, Currency: "USD", Archived: true},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "pay", Name: "Pay", Kind: domain.KindIncome},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "t1", AccountID: "a1", CategoryID: "pay", Payee: "Job", Date: today.AddDate(0, 0, -5), Amount: money.New(200_000, "USD")},
		domain.Transaction{ID: "t2", AccountID: "a1", CategoryID: "food", Payee: "Shop", Date: today.AddDate(0, 0, -2), Amount: money.New(-40_000, "USD")},
		domain.Transaction{ID: "t3", AccountID: "a1", CategoryID: "food", Payee: "Refund", Date: today.AddDate(0, 0, -2), Amount: money.New(10_000, "USD")},
		domain.Transaction{ID: "t4", AccountID: "a2", CategoryID: "food", Payee: "Cafe", Date: today.AddDate(0, 0, 5), Amount: money.New(-5_000, "EUR")},
		domain.Transaction{ID: "t5", AccountID: "a3", CategoryID: "food", Payee: "Zurich", Date: today.AddDate(0, 0, -1), Amount: money.New(-3_000, "CHF")},
		domain.Transaction{ID: "t6", AccountID: "a1", Payee: "Split", Date: today.AddDate(0, 0, -3), Amount: money.New(-6_000, "USD"),
			Splits: []domain.CategorySplit{{CategoryID: "food", Amount: money.New(-4_000, "USD")}, {CategoryID: "pay", Amount: money.New(-2_000, "USD")}}},
		domain.Transaction{ID: "t7", AccountID: "a1", TransferAccountID: "a1b", Payee: "Move", Date: today.AddDate(0, 0, -1), Amount: money.New(-1_000, "USD")},
		domain.Transaction{ID: "t7-in", AccountID: "a1b", TransferAccountID: "a1", Payee: "Move", Date: today.AddDate(0, 0, -1), Amount: money.New(1_000, "USD")},
	)
	kerneltest.Seed(t, f, kernel.Placements,
		domain.Placement{ID: "us:odd", Surface: tiles.Surface, Spec: domain.WidgetSpec{Title: "Odd", Graph: json.RawMessage(`{"lines":5}`)}},
		domain.Placement{ID: "us:bad", Surface: tiles.Surface, Spec: domain.WidgetSpec{ID: "us:bad", Title: "Broken", Kind: domain.KindKPI, Scalar: &domain.ScalarBind{Expr: "no_such_figure"}}},
	)
	svc := New(f.Kernel, Deeds{}).(service)
	ctx := t.Context()
	if _, err := svc.AddTile(ctx, Draft{ID: "us:fig", Title: "Net Worth", Kind: Figure, Width: Half, Time: ThisMonth, Lines: []Line{{Formula: "net_worth"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddTile(ctx, Draft{ID: "us:list", Title: "Txns", Kind: Records, Width: Half, Time: ThisMonth, List: List{Of: Transactions, Rows: 5}}); err != nil {
		t.Fatal(err)
	}

	got, err := svc.OpenWall(ctx, TilesQuery{})
	if err != nil {
		t.Fatal(err)
	}
	wantPage, err := svc.Page(ctx)
	if err != nil {
		t.Fatal(err)
	}
	wantTiles, err := svc.Tiles(ctx, TilesQuery{})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, row := range wantPage.Tiles {
		ids = append(ids, row.ID)
	}
	wantShown, err := svc.ShowTiles(ctx, ids, View{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Page, wantPage) {
		t.Errorf("Page mismatch:\n  got:  %+v\n  want: %+v", got.Page, wantPage)
	}
	if !reflect.DeepEqual(got.Tiles, wantTiles) {
		t.Errorf("Tiles mismatch:\n  got:  %+v\n  want: %+v", got.Tiles, wantTiles)
	}
	if !reflect.DeepEqual(got.Shown, wantShown) {
		t.Errorf("Shown mismatch:\n  got:  %+v\n  want: %+v", got.Shown, wantShown)
	}
}
