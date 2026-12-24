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

func TestShowTilesMatchesTile(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	f.Store.Write(t, "settings", "app", settings.Settings{
		BaseCurrency: "USD",
		FXRates:      currency.Quotes(map[string]float64{"EUR": 1.1}),
	})
	today := dateutil.CalendarDayUTC(f.Today())
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(500_000, "USD")},
		domain.Account{ID: "chf", Name: "Swiss", Class: domain.ClassAsset, Type: domain.TypeCash, Currency: "CHF", OpeningBalance: money.New(50_000, "CHF")},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "t1", AccountID: "chk", Date: today, Payee: "Pay", Amount: money.New(200_000, "USD")},
		domain.Transaction{ID: "t2", AccountID: "chk", Date: today, Payee: "Food", Amount: money.New(-35_000, "USD")},
		domain.Transaction{ID: "t3", AccountID: "chf", Date: today, Payee: "Rail", Amount: money.New(-5_000, "CHF")},
	)
	kerneltest.Seed(t, f, kernel.Placements,
		domain.Placement{ID: "us:odd", Surface: tiles.Surface, Spec: domain.WidgetSpec{Title: "Odd", Graph: json.RawMessage(`{"lines":5}`)}},
	)
	api := New(f.Kernel, Deeds{})
	ctx := t.Context()
	if _, err := api.AddTile(ctx, Draft{ID: "us:fig", Title: "Net Worth", Kind: Figure, Width: Half, Time: ThisMonth, Lines: []Line{{Formula: "net_worth"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.AddTile(ctx, Draft{ID: "us:list", Title: "Txns", Kind: Records, Width: Half, Time: ThisMonth, List: List{Of: Transactions, Rows: 5}}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.AddTile(ctx, Draft{ID: "us:note", Title: "Note", Kind: Note, Width: Half, Text: "Hello {{net_worth}}"}); err != nil {
		t.Fatal(err)
	}

	ids := []string{"us:fig", "us:list", "us:note", "us:odd", "us:fig", "missing"}
	got, err := api.ShowTiles(ctx, ids, View{})
	if err != nil {
		t.Fatalf("ShowTiles: %v", err)
	}
	if _, has := got["missing"]; has {
		t.Fatalf("expected missing tile to be omitted, got %+v", got["missing"])
	}
	if _, has := got["us:odd"]; !has || got["us:odd"].Trouble == nil {
		t.Fatalf("expected damaged tile us:odd with trouble, got %+v", got["us:odd"])
	}
	for _, id := range []string{"us:fig", "us:list", "us:note"} {
		want, err := api.Tile(ctx, id, View{})
		if err != nil {
			t.Fatalf("Tile(%s): %v", id, err)
		}
		if !reflect.DeepEqual(got[id], want) {
			t.Fatalf("ShowTiles[%s] mismatch:\ngot:  %+v\nwant: %+v", id, got[id], want)
		}
	}
	empty, err := api.ShowTiles(ctx, nil, View{})
	if err != nil || len(empty) != 0 {
		t.Fatalf("ShowTiles(nil) = (%v, %v), want empty", empty, err)
	}
}
