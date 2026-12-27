// SPDX-License-Identifier: MIT

package studio

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/tiles"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func TestPageWithShownCacheDepsAllTileKinds(t *testing.T) {
	ctx := t.Context()
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = true })
	f.Store.Write(t, "settings", "app", settings.Settings{
		BaseCurrency: "USD",
		FXRates:      currency.Quotes(map[string]float64{"EUR": 1.1}),
	})
	today := dateutil.CalendarDayUTC(f.Today())
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "a1", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(100_000, "USD")},
		domain.Account{ID: "a2", Name: "Euro", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "EUR", OpeningBalance: money.New(20_000, "EUR")},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "t1", AccountID: "a1", CategoryID: "food", Payee: "Shop", Date: today.AddDate(0, 0, -2), Amount: money.New(-4_000, "USD")},
		domain.Transaction{ID: "t2", AccountID: "a2", CategoryID: "food", Payee: "Cafe", Date: today.AddDate(0, 0, -1), Amount: money.New(-2_000, "EUR")},
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "rec1", Label: "Rent", Amount: money.New(-50_000, "USD"), Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, -5), AccountID: "a1", Autopost: true},
	)
	kerneltest.Seed(t, f, kernel.Artifacts,
		domain.Artifact{ID: "csv1", Name: "Sheet.csv", Kind: "sheet", Columns: []string{"Name", "Amount"}, Rows: [][]string{{"A", "10"}}},
		domain.Artifact{ID: "img1", Name: "Pic.png", Kind: artifacts.KindImage, MIME: "image/png", Bytes: []byte("png")},
	)
	// Damaged/unread tile.
	kerneltest.Seed(t, f, kernel.Placements,
		domain.Placement{ID: "us:odd", Surface: tiles.Surface, Spec: domain.WidgetSpec{Title: "Odd", Graph: json.RawMessage(`{"lines":5}`)}},
	)
	kerneltest.Seed(t, f, kernel.Workflows,
		workflow.Workflow{ID: "wf1", Name: "Alert", Condition: "my_worth < 0", Trigger: workflow.Trigger{Kind: workflow.TriggerManual}},
	)
	svc := New(f.Kernel, Deeds{}).(service)
	if _, err := svc.AddFigure(ctx, FigureDraft{Name: "my_worth", Title: "My Worth", Formula: "net_worth"}); err != nil {
		t.Fatal(err)
	}
	drafts := []Draft{
		{ID: "us:fig", Title: "Figure", Kind: Figure, Width: Half, Time: ThisMonth, Lines: []Line{{Formula: "my_worth"}}},
		{ID: "us:list", Title: "Records", Kind: Records, Width: Half, Time: ThisMonth, List: List{Of: Transactions, Rows: 5}},
		{ID: "us:chart", Title: "Chart", Kind: Chart, Width: Half, Time: ThisMonth, Chart: ChartOf{Over: Flow, Months: 6}},
		{ID: "us:note", Title: "Note", Kind: Note, Width: Half, Time: ThisMonth, Text: "Worth is {net_worth}"},
		{ID: "us:pic", Title: "Picture", Kind: Picture, Width: Half, File: File{ID: "img1", Describe: "A pic"}},
		{ID: "us:table", Title: "Table", Kind: Table, Width: Half, File: File{ID: "csv1"}},
		{ID: "us:steps", Title: "Steps", Kind: Steps, Width: Half, Time: OnPage, Steps: []Step{{ID: "s1", Kind: Take, Of: Transactions}, {ID: "s2", Kind: Show, As: Records, List: List{Rows: 5}}}},
	}
	for _, d := range drafts {
		if _, err := svc.AddTile(ctx, d); err != nil {
			t.Fatalf("AddTile(%s): %v", d.Kind, err)
		}
	}
	// Also test a bills list tile so ReadDebts/History can be reached if queried.
	if _, err := svc.AddTile(ctx, Draft{ID: "us:bills", Title: "Bills", Kind: Records, Width: Half, Time: ThisMonth, List: List{Of: Bills, Rows: 5}}); err != nil {
		t.Fatal(err)
	}
	// Use a deterministic timestamp after all seeds.
	f.Clock.Set(time.Date(today.Year(), today.Month(), today.Day(), 12, 0, 0, 0, time.UTC))

	res, calls, err := kernel.CheckCachedDeps(ctx, f.Kernel, func(r kernel.Reader) (pageWithShownResult, error) {
		res, _, err := cachedPageWithShown(r, f.Kernel.Now())
		return res, err
	})
	if err != nil {
		t.Fatalf("CheckCachedDeps failed: %v (calls=%+v)", err, calls)
	}
	if len(res.page.Tiles) < len(drafts)+2 {
		t.Fatalf("expected all %d tile kinds + bills + unread, got %d tiles", len(drafts), len(res.page.Tiles))
	}
	var outer int
	for _, call := range calls {
		if call.Hit {
			t.Fatalf("expected all cache calls to be cold, got %+v", calls)
		}
		if len(call.Missing) > 0 {
			t.Fatalf("cache call %s missing deps: %+v", call.Name, call)
		}
		if call.Name == "studio.pageWithShown" {
			outer++
			t.Logf("studio.pageWithShown read tables (%d): %v", len(call.Read), call.Read)
			t.Logf("studio.pageWithShown declared tables (%d): %v", len(call.Declared), call.Declared)
		}
	}
	if outer != 1 {
		t.Fatalf("expected 1 cold studio.pageWithShown call, got %+v", calls)
	}
	// Also verify studio.ready declares every table read by cachedReady.
	readyItems, readyCalls, err := kernel.CheckCachedDeps(ctx, f.Kernel, func(r kernel.Reader) ([]Ready, error) {
		return cachedReady(r, f.Kernel.Now())
	})
	if err != nil {
		t.Fatalf("CheckCachedDeps(ready) failed: %v (calls=%+v)", err, readyCalls)
	}
	if len(readyItems) == 0 {
		t.Fatal("expected ready tiles")
	}
	var ready int
	for _, call := range readyCalls {
		if len(call.Missing) > 0 {
			t.Fatalf("ready cache call %s missing deps: %+v", call.Name, call)
		}
		if call.Name == "studio.ready" && !call.Hit {
			ready++
		}
	}
	if ready != 1 {
		t.Fatalf("expected studio.ready to be worked out once, got %+v", readyCalls)
	}
}
