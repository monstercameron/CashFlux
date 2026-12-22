// SPDX-License-Identifier: MIT

package dashboard_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

func fresh(t *testing.T) (*kerneltest.Fixture, dashboard.API) {
	f := kerneltest.New(t)
	return f, dashboard.New(f.Kernel)
}

func done(t *testing.T) func(kernel.Receipt, error) {
	return func(_ kernel.Receipt, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
}

// shown lists the tiles on the dashboard with their width.
func shown(t *testing.T, api dashboard.API) string {
	t.Helper()
	a := arrangement(t, api)
	var out []string
	for _, tile := range a.Tiles {
		if !a.Hidden.IsHidden(tile.ID) {
			out = append(out, tile.ID+map[int]string{1: "-", 2: "", 4: "+"}[tile.ColSpan])
		}
	}
	return strings.Join(out, " ")
}

const everything = "changes+ bills budgets month recent todo worth"

func TestArrangingTheBoard(t *testing.T) {
	_, api := fresh(t)
	ctx, ok := t.Context(), done(t)
	a := arrangement(t, api)
	if got := shown(t, api); got != everything || len(a.Tiles) != 12 || a.Focus != dashboard.FocusEverything {
		t.Fatalf("standard: %s, %+v", got, a)
	}
	ok(api.Move(ctx, "worth", a.Place("budgets")))
	ok(api.Resize(ctx, "worth", dashboard.Full, 1))
	ok(api.SetHidden(ctx, []string{"recent", "todo"}, true))
	ok(api.SetHidden(ctx, []string{"goals"}, false))
	if got := shown(t, api); got != "changes+ bills worth+ budgets month goals" {
		t.Errorf("arranged: %s", got)
	}
	ok(api.RemoveTile(ctx, "month"))
	receipt, err := api.Focus(ctx, dashboard.FocusPayday)
	ok(receipt, err)
	if got := shown(t, api); got != "bills budgets goals accounts forecast" || arrangement(t, api).Focus != dashboard.FocusPayday {
		t.Errorf("payday: %s", got)
	}
	for _, focus := range dashboard.Focuses() {
		ok(api.Focus(ctx, focus))
		if n := len(arrangement(t, api).Tiles); n != 12 {
			t.Errorf("%s has %d tiles", focus, n)
		}
	}
	for name, run := range map[string]func() (kernel.Receipt, error){
		"unknown tile":  func() (kernel.Receipt, error) { return api.Move(ctx, "none", 0) },
		"past the end":  func() (kernel.Receipt, error) { return api.Move(ctx, "worth", 12) },
		"too small":     func() (kernel.Receipt, error) { return api.Resize(ctx, "worth", dashboard.Small, 1) },
		"odd width":     func() (kernel.Receipt, error) { return api.Resize(ctx, "worth", 3, 1) },
		"hide nothing":  func() (kernel.Receipt, error) { return api.SetHidden(ctx, []string{"none"}, true) },
		"unknown set":   func() (kernel.Receipt, error) { return api.Focus(ctx, "daily") },
		"set up a hole": func() (kernel.Receipt, error) { return api.Configure(ctx, "none", nil) },
		"plain id": func() (kernel.Receipt, error) {
			return api.AddTile(ctx, dashboard.NewTile{ID: "worth", Width: 1, Height: 1})
		},
	} {
		if _, err := run(); !errors.Is(err, kernel.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOptions(t *testing.T) {
	f, api := fresh(t)
	standard := arrangement(t, api)
	if o := standard.Options("recent"); o != (dashboard.Options{Rows: 5, Months: 6}) {
		t.Errorf("standard %+v", o)
	}
	if o := standard.NeedOptions(); o != (dashboard.NeedOptions{Bills: true, Budgets: true, Balances: true, Tasks: true, Unfinished: true, BillDays: 7}) {
		t.Errorf("standard needs %+v", o)
	}
	want := dashboard.Options{Rows: 10, Months: 60, AtRisk: true, Cleared: true}
	needs := dashboard.NeedOptions{Budgets: true, BillDays: 14}
	done(t)(api.Configure(t.Context(), "budgets", want.Settings()))
	done(t)(api.Configure(t.Context(), dashboard.TileAttention, needs.Settings()))
	if a := arrangement(t, api); a.Options("budgets") != want || a.NeedOptions() != needs {
		t.Errorf("saved %+v, %+v", a.Options("budgets"), a.NeedOptions())
	}
	done(t)(api.Configure(t.Context(), "budgets", nil))
	if a := arrangement(t, api); a.Options("budgets").Rows != 5 {
		t.Errorf("restored %+v", a.Options("budgets"))
	}
	f.Identity.Become(domain.RoleViewer)
	if _, err := api.Move(t.Context(), "worth", 0); err != nil {
		t.Errorf("a member who may only look cannot arrange: %v", err)
	}
	if _, err := api.RemoveTile(t.Context(), "us:x"); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a member who may only look deleted a tile: %v", err)
	}
}

func TestOwnTiles(t *testing.T) {
	f, api := fresh(t)
	ctx, ok := t.Context(), done(t)
	spec := domain.WidgetSpec{SchemaVersion: domain.WidgetSpecVersion, ID: "us:own", Kind: domain.KindKPI, Title: "Own", Scalar: &domain.ScalarBind{Expr: "net_worth"}}
	ok(api.AddTile(ctx, dashboard.NewTile{ID: "us:own", Spec: &spec, Width: 1, Height: 1}))
	ok(api.AddTile(ctx, dashboard.NewTile{ID: "vb:card", Width: 3, Height: 2}))
	if got := shown(t, api); got != everything+" us:own- vb:card" {
		t.Errorf("added: %s", got)
	}
	ok(api.Focus(ctx, dashboard.FocusGoals))
	if a := arrangement(t, api); !a.Hidden.IsHidden("us:own") || a.Specs["us:own"].Title != "Own" || !a.Own("us:own") || a.Own("worth") {
		t.Errorf("a ready-made set lost an own tile: %+v", a)
	}
	ok(api.AddTile(ctx, dashboard.NewTile{ID: "us:own", Spec: &spec, Width: 2, Height: 1}))
	ok(api.RemoveTile(ctx, "vb:card"))
	if got := shown(t, api); got != "goals forecast todo worth us:own" {
		t.Errorf("shown again: %s", got)
	}
	ok(api.RemoveTile(ctx, "us:own"))
	if a := arrangement(t, api); a.Place("us:own") >= 0 || len(kerneltest.All(t, f, kernel.Placements)) != 0 {
		t.Errorf("deleted: %+v", a)
	}
	kerneltest.Seed(t, f, kernel.Placements, domain.Placement{SchemaVersion: domain.WidgetSpecVersion, ID: "us:new", Surface: "dashboard", Spec: spec,
		Layout: dashlayout.Item{ID: "us:new", ColSpan: 4}}, domain.Placement{SchemaVersion: domain.WidgetSpecVersion, ID: "us:page", Surface: "page:x", Spec: spec})
	if got := shown(t, api); got != "goals forecast todo worth us:new+" {
		t.Errorf("made elsewhere: %s", got)
	}
}

func TestTakingOverTheOldArrangement(t *testing.T) {
	ctx := t.Context()
	for name, c := range map[string]struct {
		arrange func(*testing.T, *kerneltest.Fixture, dashboard.OldAPI)
		want    string
	}{
		"never arranged": {func(*testing.T, *kerneltest.Fixture, dashboard.OldAPI) {}, everything},
		"a ready-made set": {func(t *testing.T, _ *kerneltest.Fixture, old dashboard.OldAPI) {
			done(t)(old.Focus(ctx, "debt"))
		}, "bills accounts month forecast worth"},
		"the daily set": {func(t *testing.T, _ *kerneltest.Fixture, old dashboard.OldAPI) {
			done(t)(old.Focus(ctx, "daily"))
		}, everything},
		"arranged by hand": {func(t *testing.T, f *kerneltest.Fixture, _ dashboard.OldAPI) {
			f.Store.Write(t, "appkv", "cashflux:layout", `[{"id":"attention","colSpan":4,"rowSpan":1},{"id":"kpi-income","colSpan":1,"rowSpan":1},
				{"id":"kpi-assets","colSpan":1,"rowSpan":1},{"id":"us:own","colSpan":1,"rowSpan":1},{"id":"trend","colSpan":4,"rowSpan":2},
				{"id":"goal-states","colSpan":4,"rowSpan":1},{"id":"recent","colSpan":2,"rowSpan":2}]`)
			f.Store.Write(t, "appkv", "cashflux:dash-preset", "payday")
			f.Store.Write(t, "appkv", "cashflux:hidden-widgets", `{"recent":true,"kpi-income":true}`)
		}, "changes+ worth us:own- goals+"},
	} {
		t.Run(name, func(t *testing.T) {
			f := kerneltest.New(t)
			c.arrange(t, f, dashboard.NewOld(f.Kernel))
			api := dashboard.New(f.Kernel)
			if got := shown(t, api); got != c.want {
				t.Errorf("got %s", got)
			}
			if n := len(arrangement(t, api).Tiles); n < 12 {
				t.Errorf("only %d tiles can be shown", n)
			}
		})
	}
}

// A figure with a formula of the person's own becomes a tile of their own, which is saved with the
// first change or visit.
func TestAChangedFormulaLivesOn(t *testing.T) {
	f := kerneltest.New(t)
	old, api := dashboard.NewOld(f.Kernel), dashboard.New(f.Kernel)
	done(t)(old.Configure(t.Context(), "kpi-assets", widgetcfg.Config{"formula": "assets - 500", "format": "number"}))
	done(t)(old.Configure(t.Context(), "kpi-networth", widgetcfg.Config{"formula": "net_worth"}))
	done(t)(old.Configure(t.Context(), "trend", widgetcfg.Config{"months": "24", "showXAxis": "false"}))
	a := arrangement(t, api)
	spec := a.Specs["us:kpi-assets"]
	if spec.Scalar == nil || spec.Scalar.Expr != "assets - 500" || spec.Scalar.Format != "number" || spec.Title != "assets - 500" || spec.Validate() != nil {
		t.Fatalf("got %+v", spec)
	}
	if got := shown(t, api); got != everything+" us:kpi-assets-" || a.Options("worth").Months != 12 {
		t.Errorf("got %s and %+v", got, a.Options("worth"))
	}
	if n := len(kerneltest.All(t, f, kernel.Placements)); n != 0 {
		t.Errorf("reading stored %d tiles", n)
	}
	done(t)(api.Visit(t.Context()))
	if all := kerneltest.All(t, f, kernel.Placements); len(all) != 1 || all[0].ID != "us:kpi-assets" {
		t.Errorf("stored %+v", all)
	}
	done(t)(api.RemoveTile(t.Context(), "us:kpi-assets"))
	if got := shown(t, api); !slices.Equal(strings.Fields(got), strings.Fields(everything)) {
		t.Errorf("deleted, and still there: %s", got)
	}
}
