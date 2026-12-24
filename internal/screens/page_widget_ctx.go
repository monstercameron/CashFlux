// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/scope"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
	"github.com/monstercameron/CashFlux/internal/widgetdata"
	"github.com/monstercameron/CashFlux/internal/widgetregistry"
	"github.com/monstercameron/CashFlux/internal/widgetrender"
	"github.com/monstercameron/CashFlux/internal/widgetspec"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// widgetTypeComponent is the PageWidget.Type for live CashFlux components
// shared between the Dashboard and Custom Pages. Binding.Source holds the
// widgetregistry ID (e.g. "cashflow", "budgets", "recent", "accounts").
const widgetTypeComponent = widgetspec.TypeComponent

// liveComponentOption describes one registered Dashboard component offered in
// the Custom Page "+ Add widget" picker.
type liveComponentOption struct {
	ID      string
	Label   string
	ColSpan int
	RowSpan int
}

// liveComponentCatalog returns all registered Dashboard components that can be
// placed and configured on any Custom Page, backed by live page data APIs.
func liveComponentCatalog() []liveComponentOption {
	all := widgetregistry.Catalog()
	out := make([]liveComponentOption, 0, len(all))
	for _, d := range all {
		if d.ID == "" || d.ID == "spacer" {
			continue
		}
		if _, ok := widgetregistry.DefaultSpec(d.ID); !ok {
			continue
		}
		col, row := d.DefaultCol, d.DefaultRow
		if col < 1 {
			col = 2
		}
		if row < 1 {
			row = 1
		}
		out = append(out, liveComponentOption{
			ID:      d.ID,
			Label:   uistate.T(d.NameKey),
			ColSpan: col,
			RowSpan: row,
		})
	}
	return out
}

// componentRoute maps a registered component ID to the backing page that owns
// its data, so custom-page tiles drill into the exact same screens as the
// Dashboard.
func componentRoute(id string) string {
	switch id {
	case "kpi-networth", "kpi-assets", "kpi-liabilities", "kpi-safetospend", "accounts", "trend", "bills", "freshness":
		return "/accounts"
	case "kpi-income", "kpi-spending", "recent", "cashflow", "savings", "breakdown":
		return "/transactions"
	case "budgets":
		return "/budgets"
	case "goals", "goal-states":
		return "/goals"
	case "todo":
		return "/todo"
	case "attention":
		return "/notifications"
	case "monthly-recap":
		return "/reports"
	case "forecast":
		return "/recurring"
	case "highlight":
		return "/insights"
	case "health":
		return "/health"
	default:
		return ""
	}
}

var errCustomPageAccountDeleted = errors.New("custom page: account deleted")

// buildCustomPageRenderCtx reads what a standard tile on a custom page shows, honoring the tile's own
// account (_account) and period (_period).
func buildCustomPageRenderCtx(ctx pageCtx, tileID string, cfg widgetcfg.Config, colSpan, rowSpan int) (widgetrender.RenderCtx, error) {
	start, end, label := widgetdata.ResolvePeriod(time.Now(), ctx.Start, ctx.End, ctx.PeriodLabel, cfg[widgetdata.PeriodOverrideKey])
	var accounts scope.ReportScope
	if id := strings.TrimSpace(cfg[widgetdata.AccountScopeKey]); id != "" {
		if !slices.ContainsFunc(ctx.App.Accounts(), func(a domain.Account) bool { return a.ID == id }) {
			return widgetrender.RenderCtx{}, errCustomPageAccountDeleted
		}
		accounts.AccountIDs = []string{id}
	}
	page, err := readDashboard(ctx.App, dashboardView(start, end, accounts, map[string]widgetcfg.Config{tileID: cfg}))
	if err != nil {
		return widgetrender.RenderCtx{}, err
	}
	return withStudioData(widgetrender.RenderCtx{
		App: ctx.App, Page: page, Base: page.Worth.Net.Amount.Currency, Start: start, End: end, PeriodLabel: label,
		AttnCol: colSpan, AttnRow: rowSpan, Preview: true,
	}, accounts), nil
}

// renderLiveComponent shows a standard dashboard tile on a custom page.
func renderLiveComponent(w domain.PageWidget, ctx pageCtx, colSpan, rowSpan int) ui.Node {
	compID := w.Binding.Source
	spec, ok := widgetregistry.DefaultSpec(compID)
	if !ok {
		return P(css.Class("empty"), uistate.T("dashboard.widgetLoadFailed"))
	}
	spec.Settings = w.Config
	if w.Title != "" {
		spec.Title = w.Title
	}
	rctx, err := buildCustomPageRenderCtx(ctx, compID, w.Config, colSpan, rowSpan)
	if errors.Is(err, errCustomPageAccountDeleted) {
		return P(css.Class("empty"), uistate.T("pages.accountDeleted"))
	}
	if err != nil {
		return dashboardProblem(err)
	}
	rctx.Spec = spec
	node, rendered := safeRenderSpec(spec, rctx)
	if !rendered {
		return P(css.Class("empty"), uistate.T("dashboard.widgetLoadFailed"))
	}
	return Div(css.Class("cp-component-body"), Attr("data-testid", "cp-component-"+compID), node)
}
