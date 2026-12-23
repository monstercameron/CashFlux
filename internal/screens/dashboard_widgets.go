// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
	"github.com/monstercameron/CashFlux/internal/widgetengine"
	"github.com/monstercameron/CashFlux/internal/widgetregistry"
	"github.com/monstercameron/CashFlux/internal/widgetrender"
	"github.com/monstercameron/CashFlux/internal/widgetspec"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// kpiScope builds the engine evaluation context for a KPI tile: the numeric variable
// surface plus the non-numeric tokens a sub-label template can reference ("period",
// "base"). Money formats against the base currency.
func kpiScope(c widgetrender.RenderCtx) widgetengine.Scope {
	return widgetengine.Scope{
		TwoDecimals: uistate.Units(),
		Vars:        c.Vars,
		Strs:        map[string]string{"period": c.PeriodLabel, "base": c.Base},
		Base:        c.Base,
	}
}

// kpiPresentation carries the per-tile presentation a declarative KPI spec does not
// encode in its data binding: its fixed grid cell, figure tone, and whether to use
// the larger hero figure. The DATA (formula/format/sub) is fully in the spec and
// hydrated by widgetengine; only this layout/tone styling is code. A Tone of "sign"
// colors by the value's sign (green ≥ 0, red < 0). See §7.7.
var kpiPresentation = map[string]struct {
	Col, Row, Tone string
	Big            bool
}{
	"kpi-networth":    {"1", "2", "sign", true},
	"kpi-income":      {"2", "2", "text-up", false},
	"kpi-spending":    {"3", "2", "text-down", false},
	"kpi-liabilities": {"4", "2", "text-down", false}, // debt reads in the same red as liability balances elsewhere (Accounts card), not a one-off amber
	"kpi-assets":      {"1", "3", "text-up", false},
	"kpi-safetospend": {"2", "3", "sign", false},
}

// renderKPISpec is the generic Kind==KPI renderer: it hydrates the spec's scalar
// binding through the engine and paints the tile from the result — title from the
// registry, figure/sub from the engine, grid/tone from kpiPresentation — with NO
// per-widget Go body. This is the "spec → engine → hydrated widget" path; a
// user-edited formula/format in the tile settings overrides the seeded binding so
// the tile stays programmable.
func renderKPISpec(spec domain.WidgetSpec, c widgetrender.RenderCtx) ui.Node {
	expr, format, sub := "0", widgetspec.FormatCurrency, ""
	if spec.Scalar != nil {
		expr, format, sub = spec.Scalar.Expr, spec.Scalar.Format, spec.Scalar.Sub
	}
	if sch, ok := widgetcfg.SchemaFor(spec.ID); ok {
		if f, ok := sch.FieldByKey("formula"); ok {
			if s := f.Str(spec.Settings); s != "" {
				expr = s
			}
		}
		if f, ok := sch.FieldByKey("format"); ok {
			if s := f.Str(spec.Settings); s != "" {
				format = s
			}
		}
	}
	view, err := widgetengine.HydrateKPI(&domain.ScalarBind{Expr: expr, Format: format, Sub: sub}, kpiScope(c))
	fig, negative := view.Text, view.Value < 0
	if err != nil {
		fig = "—"
	}
	// A formula that only names a figure of the page shows that figure, exact to the cent.
	exact, isExact := dashboardFigure(c.Page, expr)
	if isExact && format == widgetspec.FormatCurrency {
		fig, negative = fmtMoney(exact.Amount), exact.Amount.IsNegative()
	}
	// savings is a declarative KPI (scalar binding "savings_rate") but rendered as a
	// gauge rather than a plain figure tile — a presentation variant of Kind==KPI.
	if spec.ID == "savings" {
		rate, unknown := view.Value, ""
		if err != nil {
			unknown = uistate.T("period.savingsUnavailable")
		}
		if period := c.Page.Period; isSavingsRate(expr) && !c.Page.Today.IsZero() {
			rate, unknown = float64(period.SavedPercent), ""
			switch {
			case period.SavedKnown:
			case period.Net.Complete() && !period.Income.Amount.IsPositive():
				unknown = uistate.T("dashboard.savingsNoIncome")
			default:
				unknown = uistate.T("period.savingsUnavailable")
			}
		}
		return savingsRateWidget(rate, unknown, spec.Settings, c.PeriodLabel)
	}
	pres := kpiPresentation[spec.ID]
	tone := pres.Tone
	if tone == "sign" {
		tone = "text-up"
		if negative {
			tone = "text-down"
		}
	}
	subText, subTone, household := view.Sub, "text-dim", ""
	switch {
	case spec.ID == "kpi-networth" && !c.Page.Today.IsZero():
		subText, subTone = worthLine(c.Page)
		if whole := c.Page.Worth.Household; whole != nil {
			household = uistate.T("dashboard.householdTotal", netWorthContext(worthSnapshot(*whole)))
		}
	case spec.ID == "kpi-safetospend" && negative:
		subText = uistate.T("dashboard.safeToSpendOver")
	case spec.ID == "kpi-safetospend":
		subText = uistate.T("dashboard.safeToSpendSub")
	case isExact && !exact.Complete():
		subText = withoutRate(exact.Missing)
	}
	title := spec.Title
	if title == "" {
		if d, ok := widgetregistry.Get(spec.ID); ok {
			title = uistate.T(d.NameKey)
		}
	}
	var body ui.Node
	switch {
	case spec.ID == "kpi-networth" && household != "":
		// Scoped net worth shows a muted "vs household total" second sub-label.
		body = Div(
			Div(ClassStr("fig t-figure-lg "+tw.Fold(tw.FontDisplay, tw.LeadingTight)+" "+tw.ColorClass(tone)),
				Attr("data-countup", ""), fig),
			Div(ClassStr("t-caption "+tw.Fold(tw.Pt15, tw.Truncate)+" "+tw.ColorClass(subTone)), Attr("title", subText), subText),
			Div(ClassStr("t-caption "+tw.Fold(tw.Pt15, tw.Truncate)+" text-dim"), Attr("title", household), household),
		)
	case pres.Big:
		body = kpiBodyHero(fig, tone, subText, subTone)
	default:
		body = kpiBody(fig, tone, subText, subTone)
	}
	return uiw.Widget(uiw.WidgetProps{
		ID: spec.ID, Title: title, Draggable: !c.Preview, Resizable: !c.Preview, Preview: c.Preview,
		GridColumn: pres.Col, GridRow: pres.Row,
		BodyClass: "kpi " + tw.Fold(tw.Flex, tw.FlexCol, tw.JustifyCenter),
		Body:      body,
	})
}

// init registers the standard tiles by their id. They read their figures from the RenderCtx, so
// custom pages can show them too. The tiles with one figure have no renderer here: renderKPISpec
// paints them from their formula.
func init() {
	R := widgetrender.Register

	R("hero", func(c widgetrender.RenderCtx) ui.Node {
		return uiw.Widget(uiw.WidgetProps{
			ID: "hero", Title: uistate.T("dashboard.heroTitle"), ChromeHover: true,
			Body: ui.CreateElement(dashboardHero, heroProps{Page: c.Page, PeriodLabel: c.PeriodLabel}),
		})
	})
	R("attention", func(c widgetrender.RenderCtx) ui.Node {
		return attentionWidget(c.Page.Tiles.Attention, c.Base, c.AttnCol, c.AttnRow)
	})
	R("budgets", budgetsTile)
	R("accounts", accountsTile)
	R("trend", trendTile)
	R("recent", recentTile)
	R("bills", billsTile)
	R("cashflow", cashFlowTile)
	R("breakdown", breakdownTile)
	R("goals", goalsWidget)
	R("goal-states", goalStatesWidget)
	R("todo", todoWidget)
	R("health", func(c widgetrender.RenderCtx) ui.Node { return ui.CreateElement(healthWidgetNode, struct{}{}) })
	R("freshness", freshnessWidget)
	R("highlight", topHighlightWidget)
	R("monthly-recap", monthlyRecapWidget)
	R("forecast", forecastWidget)
	R("smart-digest", func(c widgetrender.RenderCtx) ui.Node { return smartDigestWidget(c.App) })
	R("anomaly-hub", func(c widgetrender.RenderCtx) ui.Node { return ui.CreateElement(anomalyHubWidget, c.App) })
}
