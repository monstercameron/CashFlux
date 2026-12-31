// SPDX-License-Identifier: MIT

package syncengine_test

import (
	"encoding/json"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

func TestOverflowPoolTwoDeviceConcurrentDrawConflict(t *testing.T) {
	key := "cashflux:budgets:overflow-pool:USD"
	rawA, err := json.Marshal(domain.OverflowPoolLedger{
		Currency: "USD",
		Draws: []domain.OverflowDraw{{
			ID: "d-a", BudgetID: "dining", PeriodStart: "2026-03-01",
			At: time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC), AmountMinor: 3000,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	rawB, err := json.Marshal(domain.OverflowPoolLedger{
		Currency: "USD",
		Draws: []domain.OverflowDraw{{
			ID: "d-b", BudgetID: "travel", PeriodStart: "2026-03-01",
			At: time.Date(2026, time.March, 11, 0, 0, 0, 0, time.UTC), AmountMinor: 3000,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	local := []store.RecordChange{{Table: "app_kv", ID: key, After: rawA}}
	remote := []syncengine.ChangeBatch{{
		Version:  syncengine.BatchFormatVersion,
		ChangeID: "c-remote",
		DeviceID: "dev-2",
		Kind:     syncengine.BatchKindRecords,
		Changes:  []store.RecordChange{{Table: "app_kv", ID: key, After: rawB}},
	}}
	res := syncengine.ReconcileBatches(local, false, remote)
	wantKey := syncengine.RecordKey{Table: "app_kv", ID: key}
	if !slices.Contains(res.CollidingKeys, wantKey) {
		t.Fatalf("expected collision on %s, got %+v", wantKey, res)
	}
}

func newPoolDevice(t *testing.T, raw []byte) (*appstate.App, *apphost.Host) {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.ImportJSON(raw); err != nil {
		t.Fatal(err)
	}
	host, err := apphost.New(app, apphost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return app, host
}

func poolExport(t *testing.T, app *appstate.App) []byte {
	t.Helper()
	raw, err := app.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func poolBudgetPage(t *testing.T, host *apphost.Host) (budgets.OverflowPoolCurrency, map[string]money.Money) {
	t.Helper()
	now := dateutil.DayStart(host.Kernel.Now())
	from := dateutil.MonthStart(now)
	to := dateutil.AddMonths(from, 1).AddDate(0, 0, -1)
	page, err := host.Budgets.Page(t.Context(), budgets.View{From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	var pc budgets.OverflowPoolCurrency
	for _, c := range page.OverflowPool.Currencies {
		if c.Currency == "USD" {
			pc = c
		}
	}
	covered := make(map[string]money.Money, len(page.Budgets))
	for _, l := range page.Budgets {
		covered[l.ID] = l.PoolCovered
	}
	return pc, covered
}

func TestOverflowPoolTwoDeviceKernelCoverConflictResolveAndUndo(t *testing.T) {
	today := dateutil.DayStart(time.Now().UTC())
	prevMonth := dateutil.AddMonths(dateutil.MonthStart(today), -1)
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }

	ds := store.EmptyDataset()
	ds.Settings.BaseCurrency = "USD"
	ds.Categories = []domain.Category{
		{ID: "groceries", Name: "Groceries", Kind: domain.KindExpense},
		{ID: "dining", Name: "Dining", Kind: domain.KindExpense},
		{ID: "travel", Name: "Travel", Kind: domain.KindExpense},
	}
	ds.Accounts = []domain.Account{
		{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
	}
	ds.Budgets = []domain.Budget{
		{
			ID: "contrib", Name: "Contrib", OwnerID: budgets.Shared, Scope: domain.ScopeShared, CategoryID: "groceries",
			Period: domain.PeriodMonthly, Limit: usd(10000), RolloverMode: domain.RolloverPool,
			EffectiveFrom: prevMonth, RolloverStart: prevMonth,
		},
		{
			ID: "dining", Name: "Dining", OwnerID: budgets.Shared, Scope: domain.ScopeShared, CategoryID: "dining",
			Period: domain.PeriodMonthly, Limit: usd(10000), RolloverMode: domain.RolloverReset,
			EffectiveFrom: prevMonth, RolloverStart: prevMonth,
		},
		{
			ID: "travel", Name: "Travel", OwnerID: budgets.Shared, Scope: domain.ScopeShared, CategoryID: "travel",
			Period: domain.PeriodMonthly, Limit: usd(10000), RolloverMode: domain.RolloverReset,
			EffectiveFrom: prevMonth, RolloverStart: prevMonth,
		},
	}
	baseRaw, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}

	appA, hostA := newPoolDevice(t, baseRaw)
	appB, hostB := newPoolDevice(t, baseRaw)

	draw := func(t *testing.T, app *appstate.App, host *apphost.Host, destID string, amt int64) (kernel.Receipt, []store.RecordChange) {
		t.Helper()
		curBefore, err := app.Store().ChangeCursor()
		if err != nil {
			t.Fatal(err)
		}
		day := dateutil.DayStart(host.Kernel.Now())
		offer, err := host.Budgets.CoverOffer(t.Context(), budgets.CoverAsk{Day: day, PoolOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		st, err := kernel.Query(t.Context(), host.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
			return kernel.StampOf(r, kernel.Budgets, destID)
		})
		if err != nil {
			t.Fatal(err)
		}
		rec, err := host.Budgets.Cover(t.Context(), budgets.Cover{
			Day: day, PoolStamps: offer.PoolStamps,
			Moves: []budgets.Move{{ToID: destID, Stamp: st, FromPool: usd(amt)}},
		})
		if err != nil {
			t.Fatal(err)
		}
		_, changes, err := app.Store().ChangesSince(curBefore)
		if err != nil {
			t.Fatal(err)
		}
		return rec, changes
	}

	recA, changesA := draw(t, appA, hostA, "dining", 6000)
	_, changesB := draw(t, appB, hostB, "travel", 7000)

	rec := syncengine.ReconcileBatches(changesA, false, []syncengine.ChangeBatch{{
		Version: syncengine.BatchFormatVersion, ChangeID: "b-draw", DeviceID: "dev-B",
		Kind: syncengine.BatchKindRecords, Changes: changesB,
	}})
	wantKey := syncengine.RecordKey{Table: "appkv", ID: "cashflux:budgets:overflow-pool:USD"}
	if !rec.HasConflict || !slices.Contains(rec.CollidingKeys, wantKey) {
		t.Fatalf("expected conflict on %s, got %+v", wantKey, rec)
	}

	// Resolve with PreferLocal: ledger and destination budgets remain conserved.
	mergedLocalRaw, _, err := syncengine.MergeDatasets(poolExport(t, appA), poolExport(t, appB), changesA, rec.CollidingKeys, syncengine.PreferLocal)
	if err != nil {
		t.Fatal(err)
	}
	mergedLocalApp, mergedLocal := newPoolDevice(t, mergedLocalRaw)
	pc, covered := poolBudgetPage(t, mergedLocal)
	if pc.Drawn != usd(6000) || pc.Available != usd(4000) {
		t.Fatalf("expected resolved pool Drawn=$60 Available=$40, got %+v", pc)
	}
	if covered["dining"] != usd(6000) || !covered["travel"].IsZero() {
		t.Fatalf("expected dining=$60 travel=$0 after PreferLocal, got %+v", covered)
	}

	// Post-merge Undo on the resolved/rehydrated device conserves both ledger and destination budget.
	recPost, _ := draw(t, mergedLocalApp, mergedLocal, "travel", 2000)
	pcPost, covPost := poolBudgetPage(t, mergedLocal)
	if pcPost.Drawn != usd(8000) || pcPost.Available != usd(2000) || covPost["travel"] != usd(2000) {
		t.Fatalf("expected post-merge draw Drawn=$80 Available=$20 travel=$20, got pool=%+v covered=%+v", pcPost, covPost)
	}
	if _, err := mergedLocal.Kernel.Undo(t.Context(), recPost); err != nil {
		t.Fatalf("post-merge undo on resolved device: %v", err)
	}
	pcPostUndo, covPostUndo := poolBudgetPage(t, mergedLocal)
	if pcPostUndo.Drawn != usd(6000) || pcPostUndo.Available != usd(4000) || covPostUndo["dining"] != usd(6000) || !covPostUndo["travel"].IsZero() {
		t.Fatalf("expected post-merge undo to restore Drawn=$60 Available=$40 dining=$60 travel=$0, got pool=%+v covered=%+v", pcPostUndo, covPostUndo)
	}

	// Resolve with PreferServer: B's $70 draw wins cleanly without mixing with A's $60 draw.
	mergedServerRaw, _, err := syncengine.MergeDatasets(poolExport(t, appA), poolExport(t, appB), changesA, rec.CollidingKeys, syncengine.PreferServer)
	if err != nil {
		t.Fatal(err)
	}
	_, mergedServer := newPoolDevice(t, mergedServerRaw)
	pcSrv, covSrv := poolBudgetPage(t, mergedServer)
	if pcSrv.Drawn != usd(7000) || pcSrv.Available != usd(3000) {
		t.Fatalf("expected server-winning pool Drawn=$70 Available=$30, got %+v", pcSrv)
	}
	if !covSrv["dining"].IsZero() || covSrv["travel"] != usd(7000) {
		t.Fatalf("expected dining=$0 travel=$70 after PreferServer, got %+v", covSrv)
	}

	// Undo on winning device A restores both the pool ledger and dining budget cleanly.
	if _, err := hostA.Kernel.Undo(t.Context(), recA); err != nil {
		t.Fatalf("undo on winning device: %v", err)
	}
	pcUndo, covUndo := poolBudgetPage(t, hostA)
	if pcUndo.Drawn != usd(0) || pcUndo.Available != usd(10000) || !covUndo["dining"].IsZero() {
		t.Fatalf("expected full $100 restored after undo, got pool=%+v covered=%+v", pcUndo, covUndo)
	}
}
