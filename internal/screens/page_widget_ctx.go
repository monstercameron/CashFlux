// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/periodview"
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

// buildCustomPageRenderCtx builds a live widgetrender.RenderCtx for a Custom
// Page component tile, honoring per-widget account scope (_account) and period
// override (_period) from cfg while feeding on the exact same pure-Go data APIs
// as the Dashboard and dedicated pages. Hook-free so callers may invoke it
// conditionally.
func buildCustomPageRenderCtx(app *appstate.App, rates currency.Rates, base string, gStart, gEnd time.Time, gLabel string, dismissals freshness.Dismissals, cfg widgetcfg.Config, colSpan, rowSpan int) widgetrender.RenderCtx {
	now := time.Now()
	start, end, periodLabel := widgetdata.ResolvePeriod(now, gStart, gEnd, gLabel, cfg[widgetdata.PeriodOverrideKey])

	allAccounts := app.Accounts()
	allTxns := app.Transactions()
	scopedAccounts, scopedTxns := widgetdata.ResolveAccountScope(allAccounts, allTxns, cfg[widgetdata.AccountScopeKey])

	nw := netWorthSnapshot(app, scopedAccounts, scopedTxns, rates)
	net, assets, liabilities := nw.Net, nw.Assets, nw.Liabilities
	totals := periodview.BuildTotals(scopedTxns, start, end, rates)
	income, expense := totals.Income, totals.Expense
	if !totals.Known {
		income = money.Zero(base)
		expense = money.Zero(base)
	}

	activeCount := 0
	for _, a := range scopedAccounts {
		if !a.Archived {
			activeCount++
		}
	}
	incCount, expCount := 0, 0
	for _, t := range scopedTxns {
		if t.Date.Before(start) || !t.Date.Before(end) || t.IsTransfer() || t.ExcludeFromReports {
			continue
		}
		if t.Amount.Amount > 0 {
			incCount++
		} else if t.Amount.Amount < 0 {
			expCount++
		}
	}

	acctKey := cfg[widgetdata.AccountScopeKey]
	periodKey := cfg[widgetdata.PeriodOverrideKey]
	varsKey := fmt.Sprintf("cp|%s|%s|%s|%s", revKey(app), acctKey, periodKey, periodLabel)
	vars := memoEngineVars(varsKey, func() map[string]float64 {
		return engineenv.Vars(engineenv.Data{
			Ledger:                  budgetLedgerForTransactions(app, scopedTxns),
			Accounts:                scopedAccounts,
			Transactions:            scopedTxns,
			Members:                 app.Members(),
			Budgets:                 app.Budgets(),
			Goals:                   app.Goals(),
			Tasks:                   app.Tasks(),
			Recurring:               app.Recurring(),
			Rates:                   rates,
			Now:                     now,
			PeriodStart:             start,
			PeriodEnd:               end,
			CustomDefs:              app.CustomFieldDefs(),
			Molecules:               app.Molecules(),
			IdleBenchmarkAPRPercent: uistate.LoadPrefs().IdleCashBenchmarkAPR,
		})
	})

	nwSub := uistate.T("dashboard.assetsSub", fmtMoney(assets))
	if !nw.Complete() {
		nwSub = netWorthDisclosure(nw)
	}
	cashFlowSub := periodLabel
	if totals.Known {
		cashFlowSub = fmtMoney(totals.Net) + " · " + periodLabel
	}

	return widgetrender.RenderCtx{
		App:            app,
		Accounts:       scopedAccounts,
		Txns:           scopedTxns,
		ScopedAccounts: scopedAccounts,
		ScopedTxns:     scopedTxns,
		Rates:          rates,
		Base:           base,
		Start:          start,
		End:            end,
		PeriodTotals:   totals,
		Net:            net,
		Assets:         assets,
		Liabilities:    liabilities,
		Income:         income,
		Expense:        expense,
		PeriodLabel:    periodLabel,
		CashFlowSub:    cashFlowSub,
		IncCount:       incCount,
		ExpCount:       expCount,
		ActiveAccounts: activeCount,
		NWSub:          nwSub,
		NWTone:         "text-dim",
		AttnCol:        colSpan,
		AttnRow:        rowSpan,
		Vars:           vars,
		Dismissals:     dismissals,
		Preview:        true,
	}
}

// renderLiveComponent hydrates a registered Dashboard component placed on a
// Custom Page using buildCustomPageRenderCtx and the widget's saved Config.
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
	rctx := buildCustomPageRenderCtx(ctx.App, ctx.Rates, ctx.Base, ctx.Start, ctx.End, ctx.PeriodLabel, ctx.Dismissals, w.Config, colSpan, rowSpan)
	rctx.Spec = spec
	node, rendered := safeRenderSpec(spec, rctx)
	if !rendered {
		return P(css.Class("empty"), uistate.T("dashboard.widgetLoadFailed"))
	}
	return Div(css.Class("cp-component-body"), Attr("data-testid", "cp-component-"+compID), node)
}
