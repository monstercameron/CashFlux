// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"strings"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/period"
	"github.com/monstercameron/CashFlux/internal/scope"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
	"github.com/monstercameron/GoWebComponents/v8/css"
	"github.com/monstercameron/GoWebComponents/v8/state"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// heroOfTheDay is the dashboard's header with the figures of the open dataset.
func heroOfTheDay() ui.Node {
	_ = uistate.UseDataRevision().Get()
	accounts, window := uistate.UseActiveScope().Get(), uistate.UsePeriod().Get()
	if appstate.Default == nil {
		return ui.CreateElement(dashboardHero, heroProps{})
	}
	start, end := window.Range()
	page, err := readDashboard(appstate.Default, dashboardView(start, end, accounts, map[string]widgetcfg.Config{}))
	if err != nil {
		return dashboardProblem(err)
	}
	return ui.CreateElement(dashboardHero, heroProps{Page: page, PeriodLabel: window.Label()})
}

// dashboardHost is a mounted dashboard and the choices of its toolbar.
type dashboardHost struct {
	*render.Fixture
	Lens   state.Atom[scope.ReportScope]
	Window state.Atom[period.Window]
	Edit   state.Atom[bool]
	Mount  func(bool)
}

func mountDashboard(t *testing.T, day time.Time) *dashboardHost {
	t.Helper()
	stubBudgetRowBrowser(t)
	document := js.Global().Get("document")
	previousQuery := document.Get("querySelectorAll")
	query := js.FuncOf(func(js.Value, []js.Value) any { return []any{} })
	document.Set("querySelectorAll", query)
	previousCSS := css.SetSink(reportTestCSSSink{})
	h := &dashboardHost{Fixture: render.New(t, render.WithQueuedScheduler())}
	h.Render(ui.CreateElement(func() ui.Node {
		h.Lens, h.Window, h.Edit = uistate.UseActiveScope(), uistate.UsePeriod(), uistate.UseLayoutEdit()
		mounted := ui.UseState(false)
		h.Mount = mounted.Set
		if mounted.Get() {
			return ui.CreateElement(Dashboard)
		}
		return nil
	}))
	lens, window, edit := h.Lens.Get(), h.Window.Get(), h.Edit.Get()
	t.Cleanup(func() {
		h.Mount(false)
		h.Lens.Set(lens)
		h.Window.Set(window)
		h.Edit.Set(edit)
		h.Stabilize()
		h.Cleanup()
		css.SetSink(previousCSS)
		document.Set("querySelectorAll", previousQuery)
		query.Release()
	})
	h.Lens.Set(scope.ReportScope{})
	h.Window.Set(period.NewWindow(period.Month, day, time.Monday))
	h.Edit.Set(false)
	h.Mount(true)
	h.until(t, "the tiles", func() bool { return h.tile("recent") != "" })
	return h
}

func (h *dashboardHost) until(t *testing.T, what string, ready func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		h.Stabilize()
		if ready() {
			return
		}
	}
	t.Fatalf("the dashboard never showed %s: %s", what, h.Text())
}

func (h *dashboardHost) tile(id string) string {
	for _, node := range h.AllByTag("div") {
		if node.Attr("data-widget") == id {
			return node.Text()
		}
	}
	return ""
}

func (h *dashboardHost) wants(t *testing.T, tile string, parts ...string) {
	t.Helper()
	text := h.tile(tile)
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Fatalf("tile %s says %q, want %q", tile, text, part)
		}
	}
}

func TestDashboardFiguresFollowTheDataScopeAndPeriod(t *testing.T) {
	app := agrApp(t)
	defer app.Store().Close()
	if err := app.PutAccount(netWorthFixtureAccount("foreign", "EUR", 10000, false)); err != nil {
		t.Fatal(err)
	}
	if err := app.PutTransaction(domain.Transaction{ID: "foreign-expense", AccountID: "foreign", Desc: "Foreign purchase", Date: agrDay, Amount: money.New(-1000, "EUR")}); err != nil {
		t.Fatal(err)
	}
	if !uistate.ChangeDashboard(func(ctx context.Context, api dashboard.OldAPI) (kernel.Receipt, error) {
		return api.SetHidden(ctx, []string{"kpi-networth", "kpi-income", "kpi-spending", "savings", "cashflow", "recent"}, false)
	}) {
		t.Fatal("the tiles could not be shown")
	}
	h := mountDashboard(t, agrDay)

	// Without a rate the figures leave the euro account out and say so.
	h.wants(t, "kpi-income", "4,500.00", "2 deposits")
	h.wants(t, "kpi-spending", "1,725.00", "EUR")
	h.wants(t, "kpi-networth", "Partial total", "EUR")
	h.wants(t, "cashflow", "EUR")

	h.Lens.Set(scope.ReportScope{AccountIDs: []string{"a-check"}})
	h.Stabilize()
	if text := h.tile("kpi-spending"); strings.Contains(text, "EUR") || !strings.Contains(text, "4 expenses") {
		t.Fatalf("the scope without euros says %q", text)
	}
	h.Lens.Set(scope.ReportScope{})
	settings := app.Settings()
	settings.FXRates = currency.Quotes(map[string]float64{"EUR": 2})
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	uistate.BumpDataRevision()
	h.Stabilize()
	h.wants(t, "kpi-spending", "1,745.00", "5 expenses")
	h.wants(t, "savings", "61%")

	h.Window.Set(period.NewWindow(period.Month, agrDay.AddDate(0, 1, 0), time.Monday))
	h.Stabilize()
	h.wants(t, "kpi-income", "0.00", "0 deposits")
	h.wants(t, "savings", "—", uistate.T("dashboard.savingsNoIncome"))
}

func TestOpeningTheDashboardChangesNoRecords(t *testing.T) {
	app := agrApp(t)
	defer app.Store().Close()
	h := mountDashboard(t, agrDay)
	before := app.Placements("dashboard")
	revision := app.Rev()
	for range 3 {
		h.Mount(false)
		h.Stabilize()
		h.Mount(true)
		h.until(t, "the tiles", func() bool { return h.tile("recent") != "" })
	}
	if app.Rev() != revision || len(app.Placements("dashboard")) != len(before) || len(before) != 0 {
		t.Fatalf("opening the dashboard wrote %d placements, revision %d → %d", len(app.Placements("dashboard")), revision, app.Rev())
	}
}

// Ticking a repeating to-do on the dashboard creates the next one, as on the to-do page.
func TestTickingARepeatingTaskOnTheDashboardKeepsItsSeries(t *testing.T) {
	app := agrApp(t)
	defer app.Store().Close()
	due := time.Now().AddDate(0, 0, -1)
	if err := app.PutTask(domain.Task{
		ID: "filter", Title: "Clean the filter", Status: domain.StatusOpen, Priority: domain.PriorityHigh,
		Due: time.Date(due.Year(), due.Month(), due.Day(), 0, 0, 0, 0, time.UTC), Recurrence: domain.CadenceMonthly,
	}); err != nil {
		t.Fatal(err)
	}
	h := mountDashboard(t, agrDay)
	h.wants(t, "todo", "Clean the filter")
	for _, button := range h.AllByTag("button") {
		if button.Attr("aria-label") == uistate.T("dashboard.todoComplete", "Clean the filter") {
			button.Click()
			break
		}
	}
	h.Stabilize()
	var open, done int
	for _, task := range app.Tasks() {
		switch {
		case task.Title != "Clean the filter":
		case task.Status == domain.StatusDone:
			done++
		case task.Due.After(due):
			open++
		}
	}
	if done != 1 || open != 1 {
		t.Fatalf("%d done and %d coming, want one of each", done, open)
	}
}

func TestDashboardReadsAgainOnlyAfterAChange(t *testing.T) {
	app := agrApp(t)
	defer app.Store().Close()
	h := mountDashboard(t, agrDay)
	layouts := dashboardLayouts.Builds()
	for range 4 {
		h.Edit.Set(!h.Edit.Get())
		h.Stabilize()
	}
	if dashboardLayouts.Builds() != layouts {
		t.Fatal("rendering again built the layout again")
	}
	shown := strings.Count(h.tile("recent"), "Groceries")
	if !uistate.ChangeDashboard(func(ctx context.Context, api dashboard.OldAPI) (kernel.Receipt, error) {
		return api.Configure(ctx, "recent", widgetcfg.Config{"display": "cap", "count": "3"})
	}) {
		t.Fatal("the tile could not be set up")
	}
	h.Stabilize()
	if now := strings.Count(h.tile("recent"), "Groceries"); now >= shown && shown > 1 {
		t.Fatalf("a shorter list still shows %d of %d rows", now, shown)
	}
	h.wants(t, "recent", "Groceries")
	if !uistate.ChangeDashboard(func(ctx context.Context, api dashboard.OldAPI) (kernel.Receipt, error) {
		return api.SetHidden(ctx, []string{"recent"}, true)
	}) {
		t.Fatal("the tile could not be hidden")
	}
	h.Stabilize()
	if h.tile("recent") != "" {
		t.Fatal("a hidden tile is still on the dashboard")
	}

	appstate.Default = nil
	uistate.BumpDataRevision()
	h.Stabilize()
	if !strings.Contains(h.Text(), uistate.T("common.notReady")) {
		t.Fatal("a closed dataset is still shown")
	}
	appstate.Default = app
}
