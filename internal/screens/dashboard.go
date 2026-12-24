// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"sort"
	"strings"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/attention"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/chartspec"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/scope"
	"github.com/monstercameron/CashFlux/internal/smart"
	"github.com/monstercameron/CashFlux/internal/textutil"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
	"github.com/monstercameron/CashFlux/internal/widgetengine"
	"github.com/monstercameron/CashFlux/internal/widgetregistry"
	"github.com/monstercameron/CashFlux/internal/widgetrender"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// engineVarsTTL bounds how long a memoized engine variable surface is reused when
// its key (data revision · period · scope) is unchanged. A data edit bumps the
// revision and invalidates immediately; the TTL only caps staleness of the few
// wall-clock-relative figures (bills_due/goal_needs), which don't move minute to
// minute. 60s is a sensible balance between freshness and avoiding recompute on
// every re-render.
const engineVarsTTL = 60 * time.Second

// engineVarsMemo caches the last computed variable surface (single dashboard
// surface; wasm is single-threaded, so no lock is needed).
var engineVarsMemo struct {
	key  string
	at   time.Time
	vars map[string]float64
}

// memoEngineVars returns the cached surface when the key matches and the TTL has
// not elapsed, otherwise computes, caches, and returns a fresh one.
func memoEngineVars(key string, compute func() map[string]float64) map[string]float64 {
	now := time.Now()
	if engineVarsMemo.vars != nil && engineVarsMemo.key == key && now.Sub(engineVarsMemo.at) < engineVarsTTL {
		return engineVarsMemo.vars
	}
	v := compute()
	engineVarsMemo.key, engineVarsMemo.at, engineVarsMemo.vars = key, now, v
	return v
}

// monthVarsMemo caches the per-month engine surfaces behind "formula" series
// charts. A chart asks for the same trailing windows on every render, and each
// miss is a FULL engineenv.Vars pass — 6–24 of them per chart render without
// this. The whole cache resets when the key (revision + scope) changes or the
// TTL lapses, mirroring engineVarsMemo's freshness rules for the few
// wall-clock-sensitive atoms. wasm is single-threaded, so no lock.
var monthVarsMemo struct {
	key string
	at  time.Time
	m   map[string]map[string]float64
}

// memoMonthVars returns the cached surface for a (key, window) pair, computing
// and caching on miss.
func memoMonthVars(key string, s, e time.Time, compute func() map[string]float64) map[string]float64 {
	now := time.Now()
	if monthVarsMemo.m == nil || monthVarsMemo.key != key || now.Sub(monthVarsMemo.at) >= engineVarsTTL {
		monthVarsMemo.key, monthVarsMemo.at = key, now
		monthVarsMemo.m = map[string]map[string]float64{}
	}
	wk := s.Format("20060102") + "|" + e.Format("20060102")
	if v, ok := monthVarsMemo.m[wk]; ok {
		return v
	}
	v := compute()
	monthVarsMemo.m[wk] = v
	return v
}

// safeRender dispatches a widget through the render registry inside a recover, so a
// panic in one tile (a nil deref, a divide-by-zero, a bad slice index in its body)
// renders a contained "unavailable" tile instead of taking down the whole
// dashboard. This is the per-widget error boundary that keeps the engine stable
// across all widgets (§13.3). The fallback reuses the standard tile shell so the
// grid stays intact.
func safeRender(id string, ctx widgetrender.RenderCtx) (node ui.Node, ok bool) {
	defer func() {
		if rec := recover(); rec != nil {
			slog.Error("dashboard widget render panicked", "id", id, "recover", rec)
			node, ok = uiw.Widget(uiw.WidgetProps{
				ID: id, Title: id,
				Body: P(css.Class("empty", tw.TextDim), uistate.T("dashboard.widgetLoadFailed")),
			}), true
		}
	}()
	return widgetrender.Render(id, ctx)
}

// safeRenderSpec dispatches a placement's spec by Kind, inside the same per-widget
// error boundary as safeRender. A declarative Kind==KPI spec is hydrated through the
// engine and painted generically (renderKPISpec) with no per-widget Go body; every
// other kind falls through to the Native render registry keyed by NativeID. This is
// the seam that lets fully-composable widgets ("spec → engine → widget") and the
// irreducible Native tiles coexist on one surface.
func safeRenderSpec(spec domain.WidgetSpec, ctx widgetrender.RenderCtx) (node ui.Node, ok bool) {
	defer func() {
		if rec := recover(); rec != nil {
			slog.Error("dashboard widget render panicked", "id", spec.ID, "recover", rec)
			node, ok = uiw.Widget(uiw.WidgetProps{
				ID: spec.ID, Title: spec.ID,
				Body: P(css.Class("empty", tw.TextDim), uistate.T("dashboard.widgetLoadFailed")),
			}), true
		}
	}()
	// A custom intra-tile content layout (compound widget: hand-placed text/figure/
	// icon/divider/dataview blocks) is rendered by the content-layout engine,
	// regardless of Kind (§7.5).
	if spec.Content.Mode == domain.LayoutCustom {
		return renderCustomContent(spec, ctx), true
	}
	if widgetrender.Registered(spec.ID) {
		return widgetrender.Render(spec.ID, ctx)
	}
	switch spec.Kind {
	case domain.KindKPI:
		return renderKPISpec(spec, ctx), true
	case domain.KindList, domain.KindTable, domain.KindChart:
		return hydrateAndRenderFrame(spec, ctx)
	case domain.KindSpacer:
		return uiw.Widget(uiw.WidgetProps{ID: spec.ID, ChromeHover: true, Preview: ctx.Preview, Body: Fragment()}), true
	}
	return widgetrender.Render(spec.NativeID, ctx)
}

// periodChartAnchor is the time trailing series charts anchor their last month
// on: today while the viewed period contains it, else the period's last
// instant — so a dashboard paged to June trends UP TO June, and a future month
// trends up to that month, instead of every chart silently ending at now.
func periodChartAnchor(start, end time.Time) time.Time {
	if now := time.Now(); !now.Before(start) && now.Before(end) {
		return now
	}
	return end.Add(-time.Second)
}

// withStudioData adds what composed tiles and people's own formulas are calculated from: the
// records in view and the variables. The standard tiles read the page instead.
func withStudioData(ctx widgetrender.RenderCtx, accounts scope.ReportScope) widgetrender.RenderCtx {
	app, now := ctx.App, time.Now()
	ctx.Accounts, ctx.Txns = app.Accounts(), app.Transactions()
	ctx.Rates = app.Settings().RatesIn(ctx.Base)
	ids := scope.ResolveScope(ctx.Accounts, accounts, func(a domain.Account) string { return a.Institution })
	ctx.ScopedAccounts, ctx.ScopedTxns = scope.ApplyScopeToAccounts(ctx.Accounts, ids), scope.ApplyScopeToTxns(ctx.Txns, ids)
	view := fmt.Sprintf("%#v", accounts)
	vars := memoEngineVars(fmt.Sprintf("%s|%v|%v|%s", revKey(app), ctx.Start, ctx.End, view), func() map[string]float64 {
		data := app.EngineRecords()
		data.Accounts, data.Transactions = ctx.ScopedAccounts, ctx.ScopedTxns
		data.Ledger, data.Rates, data.Now = budgetLedgerForTransactions(app, ctx.ScopedTxns), ctx.Rates, now
		data.PeriodStart, data.PeriodEnd = ctx.Start, ctx.End
		// AC15: the interest rate people compare idle cash with, from their preferences.
		data.IdleBenchmarkAPRPercent = uistate.LoadPrefs().IdleCashBenchmarkAPR
		return engineenv.Vars(data)
	})
	ctx.Vars = withPageFigures(vars, ctx.Page)
	ctx.Frames = prepareDashboardFrames(ctx, view, now)
	return ctx
}

// majorUnits is an amount as a number for formulas and charts, never for sums.
func majorUnits(amount money.Money) float64 {
	unit := 1.0
	for range currency.Decimals(amount.Currency) {
		unit *= 10
	}
	return float64(amount.Amount) / unit
}

// frameDataCtx builds the engine DataCtx for a spec's Pipeline over the SCOPED data
// (member/institution scope), so collection/chart widgets and embedded data-view
// blocks show the same figures as the scoped KPI tiles.
func frameDataCtx(ctx widgetrender.RenderCtx) widgetengine.DataCtx {
	return frameDataCtxAt(ctx, time.Now())
}

func frameDataCtxAt(ctx widgetrender.RenderCtx, now time.Time) widgetengine.DataCtx {
	scopedLedger := budgetLedgerForTransactions(ctx.App, ctx.ScopedTxns)
	anchor := ctx.End.Add(-time.Second)
	if !now.Before(ctx.Start) && now.Before(ctx.End) {
		anchor = now
	}
	return widgetengine.DataCtx{
		Ledger: scopedLedger,
		Vars:   ctx.Vars, Base: ctx.Base,
		Accounts:     ctx.ScopedAccounts,
		Transactions: ctx.ScopedTxns,
		Budgets:      ctx.App.Budgets(),
		Categories:   ctx.App.Categories(),
		Recurring:    ctx.App.Recurring(),
		Rates:        ctx.Rates,
		Start:        ctx.Start, End: ctx.End, Now: now,
		// Trailing chart windows follow the VIEWED period, not the wall clock,
		// so paging the dashboard to another month moves the series with it
		// (parity-scan dashboard period contract). Bills/current-state sources
		// keep reading Now.
		ChartAnchor: anchor,
		// The per-month variable surface behind "formula" series charts —
		// scoped like the KPI tiles, re-windowed per month, and memoized per
		// (revision, scope, window) so a chart's trailing months compute once,
		// not on every render.
		MonthVars: func(s, e time.Time) map[string]float64 {
			key := revKey(ctx.App) + "|" + acctSig(ctx.ScopedAccounts)
			return memoMonthVars(key, s, e, func() map[string]float64 {
				data := ctx.App.EngineRecords()
				data.Accounts, data.Transactions = ctx.ScopedAccounts, ctx.ScopedTxns
				data.Ledger, data.Rates, data.Now = scopedLedger, ctx.Rates, monthEndNow(now, e)
				data.PeriodStart, data.PeriodEnd = s, e
				return engineenv.Vars(data)
			})
		},
	}
}

func hydrateDashboardFrame(pipe *domain.Pipeline, ctx widgetrender.RenderCtx) (domain.Frame, error) {
	if ctx.Frames != nil {
		return ctx.Frames.Hydrate(pipe)
	}
	return widgetengine.HydrateFrame(pipe, frameDataCtx(ctx))
}

// hydrateAndRenderFrame resolves the content of a composed List, Table or Chart and paints it.
func hydrateAndRenderFrame(spec domain.WidgetSpec, ctx widgetrender.RenderCtx) (ui.Node, bool) {
	frame, err := hydrateDashboardFrame(spec.Pipeline, ctx)
	if err != nil {
		slog.Warn("dashboard: hydrate frame failed", "id", spec.ID, "err", err)
		return nil, false
	}
	// The transactions table paints its own frame; composed tiles have no renderer of their own.
	if node, ok := widgetrender.RenderFrame(spec.ID, frame, ctx); ok {
		return node, true
	}
	return renderGenericFrame(spec, frame, ctx), true
}

// renderGenericFrame paints any Frame for a Studio-designed List/Table/Chart widget,
// driven entirely by the Frame's typed columns (no hardcoded per-widget layout): a
// chart projects an x/value series; a list shows a label/value row per record.
func renderGenericFrame(spec domain.WidgetSpec, fr domain.Frame, ctx widgetrender.RenderCtx) ui.Node {
	title := spec.Title
	if title == "" {
		title = "Widget"
	}
	if spec.Kind == domain.KindChart {
		return uiw.Widget(uiw.WidgetProps{
			ID: spec.ID, Title: title, Draggable: !ctx.Preview, Resizable: !ctx.Preview, Preview: ctx.Preview,
			BodyClass: tw.Fold(tw.Flex, tw.FlexCol, tw.MinH0),
			Body:      genericChartBody(fr, ctx.Base),
		})
	}
	return uiw.Widget(uiw.WidgetProps{
		ID: spec.ID, Title: title, Draggable: !ctx.Preview, Resizable: !ctx.Preview, Preview: ctx.Preview,
		BodyClass: tw.Fold(tw.OverflowHidden, tw.Flex, tw.FlexCol, tw.MinH0),
		Body:      ui.CreateElement(genericListWidget, genericListProps{Spec: spec, Frame: fr, Base: ctx.Base}),
	})
}

// frameLabelCol / frameValueCol pick sensible columns for generic rendering: the
// first string column is the label; the value prefers money, then percent, then a
// number column (the last such column, so a series' "value" beats its "t").
func frameLabelCol(fr domain.Frame) (domain.Field, bool) {
	for _, f := range fr.Fields {
		if f.Type == domain.FieldString {
			return f, true
		}
	}
	return domain.Field{}, false
}

func frameValueCol(fr domain.Frame) (domain.Field, bool) {
	var out domain.Field
	found := false
	for _, f := range fr.Fields {
		switch f.Type {
		case domain.FieldMoney, domain.FieldPercent, domain.FieldNumber:
			out, found = f, true
		}
	}
	return out, found
}

// monthEndNow returns the last calendar day of the month ending at exclusive
// bound e, capped at today so past months value balances as of their own end
// rather than today.
func monthEndNow(now, e time.Time) time.Time {
	if e.IsZero() {
		return now
	}
	ny, nm, nd := now.Date()
	today := time.Date(ny, nm, nd, 0, 0, 0, 0, time.UTC)
	ey, em, ed := e.Date()
	end := time.Date(ey, em, ed-1, 0, 0, 0, 0, time.UTC)
	if end.After(today) {
		return today
	}
	return end
}

// frameRowCurrency returns the row's own currency column when present and
// non-empty, falling back to base.
func frameRowCurrency(fr domain.Frame, i int, base string) string {
	if curCol, ok := fr.Column("currency"); ok {
		if cur := curCol.Str(i); cur != "" {
			return cur
		}
	}
	return base
}

// missingRatesNote names currencies omitted because they have no exchange rate.
func missingRatesNote(missing []string) ui.Node {
	if len(missing) == 0 {
		return Fragment()
	}
	return P(css.Class("t-caption", tw.TextDim), uistate.T("dashboard.withoutRate", strings.Join(missing, ", ")))
}

// genericListBody renders a Frame as label/value rows.
func genericListBody(fr domain.Frame, base string) ui.Node {
	if fr.Rows == 0 {
		return Div(
			P(css.Class("empty t-body", tw.TextDim), uistate.T("dashboard.noDataYet")),
			missingRatesNote(fr.Missing),
		)
	}
	labelCol, hasLabel := frameLabelCol(fr)
	valCol, _ := frameValueCol(fr)
	rows := make([]ui.Node, 0, fr.Rows)
	for i := 0; i < fr.Rows; i++ {
		label := fmt.Sprintf("%d", i+1)
		if hasLabel {
			label = labelCol.Str(i)
		}
		rows = append(rows, Div(css.Class("t-body", tw.Flex, tw.JustifyBetween, tw.Py25, tw.BorderB, tw.BorderLine70),
			Span(css.Class(tw.TextDim), label),
			Span(css.Class("fig", tw.FontDisplay), dataViewValue(valCol, i, frameRowCurrency(fr, i, base))),
		))
	}
	return Div(css.Class("t-body"), Div(rows), missingRatesNote(fr.Missing))
}

// genericChartSpec builds the chartspec.Spec for a Frame. Cash-flow frames with
// both "income" and "expense" columns plot both series; formula gaps (nil
// entries) are omitted rather than drawn as zero.
func genericChartSpec(fr domain.Frame, base string) (chartspec.Spec, bool) {
	valCol, hasVal := frameValueCol(fr)
	if !hasVal {
		return chartspec.Spec{}, false
	}
	div := 1.0
	for i := 0; i < currency.Decimals(base); i++ {
		div *= 10
	}
	scale := func(t domain.FieldType, v float64) float64 {
		switch t {
		case domain.FieldMoney:
			return v / div
		case domain.FieldPercent:
			// Percent columns carry 0–100 (the convention every source and the
			// row formatter use); the axis's d3 "~%" format expects a fraction —
			// without this a 60% savings rate charted as "6000%".
			return v / 100
		}
		return v
	}
	tCol, isSeries := fr.Column("t")
	incCol, hasInc := fr.Column("income")
	expCol, hasExp := fr.Column("expense")
	yFmt := ".3~s"
	if valCol.Type == domain.FieldMoney && currency.Symbol(base) == "$" {
		yFmt = "$.3~s"
	} else if valCol.Type == domain.FieldPercent {
		yFmt = "~%"
	}
	if isSeries && hasInc && hasExp && incCol.Type == domain.FieldMoney && expCol.Type == domain.FieldMoney {
		incPts := make([]chartspec.Point, 0, fr.Rows)
		expPts := make([]chartspec.Point, 0, fr.Rows)
		for i := 0; i < fr.Rows; i++ {
			lbl := time.Unix(int64(tCol.Num(i)), 0).UTC().Format("Jan '06")
			if i < len(incCol.Values) && incCol.Values[i] != nil {
				incPts = append(incPts, chartspec.Point{X: float64(i), Y: scale(incCol.Type, incCol.Num(i)), Label: lbl})
			}
			if i < len(expCol.Values) && expCol.Values[i] != nil {
				expPts = append(expPts, chartspec.Point{X: float64(i), Y: scale(expCol.Type, expCol.Num(i)), Label: lbl})
			}
		}
		var series []chartspec.Series
		if len(incPts) > 0 {
			series = append(series, chartspec.Series{Name: uistate.T("dashboard.income"), Color: "#54b884", Points: incPts})
		}
		if len(expPts) > 0 {
			series = append(series, chartspec.Series{Name: uistate.T("dashboard.spending"), Color: "#d8716f", Points: expPts})
		}
		return chartspec.Spec{
			Kind:   chartspec.Line,
			Series: series,
			Y:      chartspec.Axis{Format: yFmt},
			Legend: len(series) > 1,
		}, len(series) > 0
	}
	pts := make([]chartspec.Point, 0, fr.Rows)
	kind := chartspec.Bar
	if isSeries {
		kind = chartspec.Area
		for i := 0; i < fr.Rows; i++ {
			if i >= len(valCol.Values) || valCol.Values[i] == nil {
				continue
			}
			// .UTC(): series timestamps are UTC calendar boundaries; local-zone
			// reconstruction shifts a month-start label to the previous month
			// west of UTC (C339).
			pts = append(pts, chartspec.Point{X: float64(i), Y: scale(valCol.Type, valCol.Num(i)), Label: time.Unix(int64(tCol.Num(i)), 0).UTC().Format("Jan '06")})
		}
	} else {
		labelCol, hasLabel := frameLabelCol(fr)
		for i := 0; i < fr.Rows; i++ {
			if i >= len(valCol.Values) || valCol.Values[i] == nil {
				continue
			}
			lbl := fmt.Sprintf("%d", i+1)
			if hasLabel {
				lbl = labelCol.Str(i)
			}
			pts = append(pts, chartspec.Point{X: float64(i), Y: scale(valCol.Type, valCol.Num(i)), Label: lbl})
		}
	}
	return chartspec.Spec{
		Kind:   kind,
		Series: []chartspec.Series{{Name: uistate.T("dashboard.seriesValue"), Points: pts}},
		Y:      chartspec.Axis{Format: yFmt},
	}, len(pts) > 0
}

// genericChartBody projects a Frame into an area/line chart (time series: a "t"
// column + value, or income + expense) or a bar chart (categorical: a label
// column + a value). Falls back to a list when neither shape is present.
func genericChartBody(fr domain.Frame, base string) ui.Node {
	if fr.Rows == 0 {
		return Div(
			P(css.Class("empty t-body", tw.TextDim), uistate.T("dashboard.noDataYet")),
			missingRatesNote(fr.Missing),
		)
	}
	spec, ok := genericChartSpec(fr, base)
	if !ok {
		if _, hasVal := frameValueCol(fr); !hasVal {
			return genericListBody(fr, base)
		}
		return Div(
			P(css.Class("empty t-body", tw.TextDim), uistate.T("dashboard.noDataYet")),
			missingRatesNote(fr.Missing),
		)
	}
	chart := uiw.Chart(uiw.ChartProps{Spec: spec, Height: "100%", Class: "trend-chart"})
	if len(fr.Missing) == 0 {
		return chart
	}
	return Div(css.Class(tw.Flex, tw.FlexCol, tw.MinH0, tw.HFull),
		Div(css.Class(tw.Flex1, tw.MinH0), chart),
		missingRatesNote(fr.Missing),
	)
}

// userSpecPrefix namespaces a Studio-designed widget's id (and its dashboard-layout
// Item.ID) so the dashboard renders it from its persisted WidgetSpec rather than the
// built-in registry. Distinct from vbCardPrefix ("wb:", cardgraph cards).
const userSpecPrefix = "us:"

// renderCustomContent is the intra-tile content-layout engine (§7.5): it composes a
// compound widget body from the spec's hand-placed Blocks (text / figure / icon /
// divider / spacer / dataview), each hydrated by widgetengine and styled by the
// per-block Style merged over the tile Style. Blocks stack in order in a wrapping
// flex row; a Block.ColSpan (1–4 of an internal 4-col content grid) sets its width
// so figures can sit side by side. The tile carries the spec's token-first Style.
func renderCustomContent(spec domain.WidgetSpec, ctx widgetrender.RenderCtx) ui.Node {
	sc := kpiScope(ctx)
	blocks := make([]ui.Node, 0, len(spec.Content.Blocks))
	for _, b := range spec.Content.Blocks {
		blocks = append(blocks, renderBlock(spec, b, ctx, sc))
	}
	title := spec.Title
	if title == "" {
		if d, ok := widgetregistry.Get(spec.ID); ok {
			title = uistate.T(d.NameKey)
		}
	}
	return uiw.Widget(uiw.WidgetProps{
		ID: spec.ID, Title: title, Draggable: !ctx.Preview, Resizable: !ctx.Preview, Preview: ctx.Preview,
		Style: spec.Style.CSS(),
		// Content model: a 4-column CSS grid (NOT the surface packer) — blocks stack in
		// order at intrinsic height, each spanning Block.ColSpan columns so figures can
		// sit side by side. Grid gap is subtracted from track widths, so spans never
		// overflow the row (a flex basis + gap would wrap; §7.5).
		Body: Div(Style(map[string]string{
			"display":               "grid",
			"grid-template-columns": "repeat(4, minmax(0, 1fr))",
			"gap":                   "var(--space-1) var(--space-3)",
			"align-items":           "baseline",
		}), blocks),
	})
}

// blockWidthStyle sets a block's column span on the internal 4-column content grid
// (ColSpan 0 or ≥4 → full row); min-width:0 lets long text truncate inside the cell.
func blockWidthStyle(colSpan int) map[string]string {
	span := colSpan
	if span <= 0 || span > 4 {
		span = 4
	}
	return map[string]string{"grid-column": fmt.Sprintf("span %d", span), "min-width": "0"}
}

// blockTypographyCSS applies only color / font-weight / text-align to a block,
// inheriting the tile Style per-property and overriding with the block's own. The
// tile owns background/border/accent (§7.5), so those are never emitted per-block.
func blockTypographyCSS(tile, block domain.Style) map[string]string {
	out := map[string]string{}
	pick := func(b, t string) string {
		if b != "" {
			return b
		}
		return t
	}
	if v := pick(block.Text, tile.Text); v != "" {
		out["color"] = v
	}
	if v := pick(block.FontWeight, tile.FontWeight); v != "" {
		out["font-weight"] = v
	}
	if v := pick(block.Align, tile.Align); v != "" {
		out["text-align"] = v
	}
	return out
}

// renderBlock renders one content Block to a node, applying its width + typography.
func renderBlock(spec domain.WidgetSpec, b domain.Block, ctx widgetrender.RenderCtx, sc widgetengine.Scope) ui.Node {
	style := blockWidthStyle(b.ColSpan)
	for k, v := range blockTypographyCSS(spec.Style, b.Style) {
		style[k] = v
	}
	switch b.Kind {
	case domain.BlockText:
		// C362: a preset block's copy resolves through the catalog at render time;
		// text the user typed carries no key and is left alone.
		return Div(css.Class("t-body"), Style(style), Text(widgetengine.HydrateBlockWith(b, sc, uistate.T)))
	case domain.BlockFigure:
		return Div(ClassStr("fig t-figure "+tw.Fold(tw.FontDisplay, tw.LeadingTight)), Style(style), Text(widgetengine.HydrateBlock(b, sc)))
	case domain.BlockIcon:
		name := b.Bind
		if name == "" {
			name = b.Text
		}
		return Div(Style(style), uiw.Icon(icon.Name(name), css.Class(tw.W5, tw.H5)))
	case domain.BlockDivider:
		// var(--border), not var(--line) — --line is an undefined token (the C2
		// landmine): it resolved to nothing and the divider rendered invisible.
		return Div(Style(map[string]string{"grid-column": "1 / -1", "height": "1px", "margin": "var(--space-2) 0", "background": "var(--border)"}))
	case domain.BlockSpacer:
		return Div(Style(map[string]string{"grid-column": fmt.Sprintf("span %d", max(b.ColSpan, 1))}))
	case domain.BlockDataView:
		return renderBlockDataView(spec, ctx, style)
	}
	return Fragment()
}

// renderBlockDataView embeds the widget's own Pipeline Frame as a compact label/value
// list inside a custom layout (the "table beneath a caption" case, §7.5). Renders the
// first column as the label and the last as the value, up to six rows.
func renderBlockDataView(spec domain.WidgetSpec, ctx widgetrender.RenderCtx, style map[string]string) ui.Node {
	style["grid-column"] = "1 / -1"
	if spec.Pipeline == nil {
		return Div(Style(style))
	}
	fr, err := hydrateDashboardFrame(spec.Pipeline, ctx)
	if err != nil || fr.Rows == 0 || len(fr.Fields) == 0 {
		return Div(css.Class("t-caption", tw.TextDim), Style(style), uistate.T("common.noDataYet"))
	}
	labelCol := fr.Fields[0]
	valCol := fr.Fields[len(fr.Fields)-1]
	n := fr.Rows
	if n > 6 {
		n = 6
	}
	rows := make([]ui.Node, 0, n)
	for i := 0; i < n; i++ {
		rows = append(rows, Div(css.Class("t-body", tw.Flex, tw.JustifyBetween),
			Span(css.Class(tw.TextDim), labelCol.Str(i)),
			Span(css.Class("fig", tw.FontDisplay), dataViewValue(valCol, i, frameRowCurrency(fr, i, ctx.Base))),
		))
	}
	return Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap1), Style(style), Div(rows), missingRatesNote(fr.Missing))
}

// dataViewValue formats a frame cell for a data-view row by column type.
func dataViewValue(f domain.Field, i int, base string) string {
	if i < 0 || i >= len(f.Values) || f.Values[i] == nil {
		return "—"
	}
	switch f.Type {
	case domain.FieldMoney:
		return fmtMoney(money.New(f.Int64(i), base))
	case domain.FieldPercent:
		return fmt.Sprintf("%d%%", int(f.Num(i)))
	case domain.FieldNumber:
		return fmt.Sprintf("%g", f.Num(i))
	}
	return f.Str(i)
}

// bentoFlipDriver animates the tiles to their new places after the arrangement changed. It shows
// nothing itself, and it is keyed on the arrangement only: a drag that is still going on does not
// run it.
func bentoFlipDriver() ui.Node {
	arrangement := uistate.UseDashboard()
	signature := string(arrangement.Order)
	for _, tile := range arrangement.Tiles {
		signature += fmt.Sprintf("|%s:%dx%d:%d", tile.ID, tile.ColSpan, tile.RowSpan, tile.Importance)
	}
	ui.UseEffect(func() func() {
		uiw.FlipBento()
		return nil
	}, signature)
	return Fragment()
}

// Dashboard shows headline metrics in the candidate-C bento grid, driven by the
// live store and the shared time-resolution window.
func Dashboard() ui.Node {
	revision := uistate.UseDataRevision().Get()
	app := appstate.Default
	if app == nil {
		return Div(css.Class("bento"), Div(css.Class("w"), Div(css.Class("wbody"), P(css.Class("empty"), uistate.T("common.notReady")))))
	}
	return ui.CreateElement(dashboardController, dashboardControllerProps{App: app, Revision: revision})
}

type dashboardControllerProps struct {
	App      *appstate.App
	Revision int
}

func dashboardController(props dashboardControllerProps) ui.Node {
	app := props.App
	arrangement := uistate.UseDashboard()
	accountScope := uistate.UseActiveScope().Get()
	window := uistate.UsePeriod().Get()
	_ = uistate.UsePrefs().Get()
	layoutEditing := uistate.UseLayoutEdit().Get()

	// The headline comes first; the tiles are calculated and mounted about 300ms after the first
	// paint.
	dashReady := useAfterSettle("dashboard")
	start, end := window.Range()
	view := dashboardView(start, end, accountScope, nil)
	if !dashReady {
		view.Tiles = map[string]widgetcfg.Config{}
	}
	page, err := readDashboard(app, view)

	// W-15: count the headline figures up when they change.
	kpiSig := fmt.Sprintf("%d|%d|%d|%d", page.Worth.Net.Amount.Amount, page.Period.Income.Amount.Amount,
		page.Period.Spending.Amount.Amount, page.Worth.Debts.Amount.Amount)
	ui.UseEffect(func() func() {
		if fn := js.Global().Get("cashfluxCountUpScan"); fn.Type() == js.TypeFunction {
			fn.Invoke()
		}
		return nil
	}, kpiSig)

	if err != nil {
		return dashboardProblem(err)
	}

	rctx := widgetrender.RenderCtx{
		App: app, Page: page, Base: page.Worth.Net.Amount.Currency, Start: start, End: end, PeriodLabel: window.Label(),
	}
	rctx.AttnCol, rctx.AttnRow = spanOf(arrangement.Tiles, "attention")
	if dashReady {
		rctx = withStudioData(rctx, accountScope)
	}

	// no-touch-chrome hides the drag and resize handles on touch screens (L33); data-layout-edit
	// hides them outside the edit-layout mode (#76).
	layoutEditAttr := "off"
	if layoutEditing {
		layoutEditAttr = "on"
	}
	prepared := prepareDashboardLayout(app, dashReady, arrangement)
	tiles := make([]any, 0, len(prepared.Entries)+4)
	tiles = append(tiles, css.Class("bento no-touch-chrome"), Attr("data-layout-edit", layoutEditAttr), ui.CreateElement(bentoFlipDriver))
	for _, entry := range prepared.Entries {
		if entry.Placement != nil {
			rctx.Spec = entry.Placement.Spec
			if node, ok := safeRenderSpec(entry.Placement.Spec, rctx); ok {
				tiles = append(tiles, node)
			}
			continue
		}
		card := entry.Published
		if node := vbPublishedWidget(strings.TrimPrefix(card.ID, vbCardPrefix), card.ColSpan, card.RowSpan); node != nil {
			tiles = append(tiles, node)
		}
	}
	if !dashReady && !page.Empty {
		tiles = append(tiles, dashGridSkeleton())
	}

	var hero ui.Node
	if prepared.Hero != nil {
		rctx.Spec = prepared.Hero.Spec
		if node, ok := safeRender("hero", rctx); ok {
			hero = node
		}
	}
	if hero == nil {
		hero = ui.CreateElement(dashboardHero, heroProps{Page: page, PeriodLabel: rctx.PeriodLabel})
	}

	return Fragment(
		// The decorative banner (B20) is driven by CSS alone.
		Div(css.Class("app-banner"), Attr("aria-hidden", "true")),
		hero,
		// C329: the getting-started steps.
		ui.CreateElement(dashOnboardCard, page.Setup),
		// E-DB: what changed since the last visit.
		ui.CreateElement(dashWhatChangedCard),
		// C271: notifications that arrived since the Notification Center was last opened.
		ui.CreateElement(dashCatchUpCard),
		// #62: unfinished work to go back to.
		ui.CreateElement(dashResumeCard),
		If(layoutEditing && !page.Empty,
			Div(css.Class("dash-edit-hint"), Attr("data-testid", "dash-edit-hint"), Attr("role", "note"),
				uistate.T("dashboard.editLayoutHint"))),
		// C8: an empty household gets the welcome and the steps, not a wall of $0 tiles.
		If(!page.Empty, Div(tiles...)),
	)
}

// dashGridSkeleton renders a transient placeholder band shown in the bento grid
// during the first-paint window while the real tiles are deferred (dashReady).
// It reserves roughly the grid's height with a few shimmer blocks at
// representative spans so the dashboard reads as "loading", not "empty then
// suddenly full". aria-hidden — it carries no information, only reassurance.
func dashGridSkeleton() ui.Node {
	spans := []string{"1 / span 4", "1 / span 2", "3 / span 2", "1 / span 2", "3 / span 2"}
	blocks := make([]any, 0, len(spans)+2)
	blocks = append(blocks,
		css.Class("dash-skeleton"),
		Attr("data-testid", "dash-skeleton"),
		Attr("aria-hidden", "true"),
	)
	for _, gc := range spans {
		blocks = append(blocks, Div(css.Class("dash-skel-tile"), Style(map[string]string{"grid-column": gc})))
	}
	return Div(blocks...)
}

// dashCatchUpCard is a dismissible "While you were away" bento-adjacent card
// (C271). It appears above the bento grid when new notifications have arrived
// since the last time the user opened the Notification Center, giving a
// glanceable count with a direct link to the center. Dismissed per session
// (the dismissed state resets on reload); lastSeen is read from the KV store
// so the count is exactly what the Notification Center would show as "new".
func dashCatchUpCard() ui.Node {
	dismissedAtom := ui.UseState(false)
	nav := router.UseNavigate()

	feed := uistate.UseNotifyFeed().Get()
	now := time.Now().Unix()
	visible := uistate.VisibleFeed(feed, now)
	lastSeen := loadLastSeen()
	newCount := len(uistate.NewSinceLastSeen(visible, lastSeen))

	// Hide when: dismissed this session; first-ever open (lastSeen==0); no new items.
	if dismissedAtom.Get() || lastSeen == 0 || newCount == 0 {
		return nil
	}

	body := uistate.T("dashboard.catchUpBodyOne")
	if newCount > 1 {
		body = uistate.T("dashboard.catchUpBody", newCount)
	}

	onView := ui.UseEvent(func() {
		nav.Navigate(uistate.RoutePath("/notifications"))
	})
	onDismiss := ui.UseEvent(func() {
		dismissedAtom.Set(true)
	})

	return Div(
		css.Class("catchup-card"),
		Attr("data-testid", "dash-catchup-card"),
		Attr("role", "complementary"),
		Attr("aria-label", uistate.T("dashboard.catchUpTitle")),
		Div(css.Class("catchup-card-body"),
			Span(css.Class("catchup-card-icon"), "🔔"),
			Div(css.Class("catchup-card-text"),
				Strong(uistate.T("dashboard.catchUpTitle")),
				P(body),
			),
		),
		Div(css.Class("catchup-card-actions"),
			Button(css.Class("btn", "btn-primary"), Type("button"), OnClick(onView),
				uistate.T("dashboard.catchUpLink")),
			Button(css.Class("btn"), Type("button"), OnClick(onDismiss),
				uistate.T("notifications.catchUpDismiss")),
		),
	)
}

// humanizeStaleDays renders an account's days-since-update as a calm, capped
// label rather than a raw day count: a four-year-old sample balance reads "4y+",
// not an alarming "1460d". Days stay literal up to two months, then collapse to
// months and finally years so the freshness chips never shout a giant number.
func humanizeStaleDays(days int) string {
	switch {
	case days < 1:
		return "today"
	case days < 60:
		return fmt.Sprintf("%dd", days)
	case days < 365:
		return fmt.Sprintf("%dmo", days/30)
	default:
		return fmt.Sprintf("%dy+", days/365)
	}
}

// freshAcctChipProps configures one stale-account chip in the freshness card.
type freshAcctChipProps struct {
	AcctID string
	Name   string
	Age    string
}

// freshAcctChip is a per-account REPAIR affordance (parity scan: connection
// health needs actions, not just information): clicking a stale account jumps
// to its row on /accounts — flashed via the deep-link seam — where its balance
// can be confirmed or corrected. Own component so its UseEvent hook is
// registered outside the chips loop (CLAUDE.md hooks gotcha).
func freshAcctChip(p freshAcctChipProps) ui.Node {
	nav := router.UseNavigate()
	click := ui.UseEvent(func() {
		uistate.SetDeepLinkFocus(`[data-testid="acct-row-` + p.AcctID + `"]`)
		nav.Navigate(uistate.RoutePath("/accounts"))
	})
	return Button(css.Class("member-chip fresh-chip"), Type("button"),
		Title(uistate.T("dashboard.freshChipTitle", p.Name)),
		Attr("data-testid", "fresh-chip-"+p.AcctID),
		OnClick(click),
		Span(p.Name),
		Span(css.Class("fig", tw.TextWarn), "· "+p.Age),
	)
}

// freshUpdateButton is the freshness card's primary repair action: open
// /accounts, where every balance can be confirmed, corrected, or mass-marked
// updated. Own component for its UseEvent hook.
func freshUpdateButton(struct{}) ui.Node {
	nav := router.UseNavigate()
	click := ui.UseEvent(func() { nav.Navigate(uistate.RoutePath("/accounts")) })
	return Button(css.Class("btn", "btn-primary"), Type("button"),
		Title(uistate.T("dashboard.updateBalancesTitle")),
		Attr("data-testid", "fresh-update-btn"),
		OnClick(click),
		uistate.T("dashboard.updateBalances"),
	)
}

// freshnessWidget lists the account balances nobody has confirmed for too long.
func freshnessWidget(c widgetrender.RenderCtx) ui.Node {
	facts := c.Page.Tiles.Unconfirmed
	if facts == nil {
		return Fragment()
	}
	var body ui.Node
	if len(facts.Rows) == 0 {
		body = P(css.Class("t-body", tw.TextUp), uistate.T("dashboard.allFresh"))
	} else {
		// A long list never overflows the tile; the sentence above it has the full count.
		const maxChips = 4
		shown := facts.Rows[:min(maxChips, len(facts.Rows))]
		chips := make([]ui.Node, 0, len(shown)+1)
		for _, row := range shown {
			chips = append(chips, ui.CreateElement(freshAcctChip, freshAcctChipProps{
				AcctID: row.ID, Name: row.Name, Age: humanizeStaleDays(row.Days),
			}))
		}
		if extra := len(facts.Rows) - len(shown); extra > 0 {
			chips = append(chips, Span(css.Class("member-chip", tw.TextDim), fmt.Sprintf("+%d more", extra)))
		}
		body = Div(
			P(css.Class("t-body", tw.TextDim, tw.Mb2), uistate.T("dashboard.staleCount", len(facts.Rows))),
			Div(css.Class(tw.Flex, tw.FlexWrap, tw.Gap2, tw.ItemsCenter), chips),
			ui.CreateElement(freshnessActions, struct{}{}),
		)
	}
	// EC-20: how much of the page can be relied on, in visible text rather than a tooltip.
	standing := freshnessStandingLine(facts.Coverage)
	return uiw.Widget(uiw.WidgetProps{
		ID: "freshness", Title: uistate.T("dashboard.freshness"), Draggable: true, Resizable: true,
		GridColumn: "1 / span 4", GridRow: "8",
		Body: Fragment(
			If(standing != "", P(css.Class("t-body", tw.TextDim, tw.Mb2),
				Attr("data-testid", "freshness-standing"), standing)),
			body,
		),
	})
}

// freshnessActions are what a person can do about balances that need confirming.
func freshnessActions(struct{}) ui.Node {
	nav := router.UseNavigate()
	remind := ui.UseEvent(func() {
		var reminded dashboard.Reminded
		if !uistate.ChangeDashboard(func(ctx context.Context, api dashboard.OldAPI) (receipt kernel.Receipt, err error) {
			reminded, err = api.RemindToConfirm(ctx, dashboard.Reminder{ID: kernel.NewID(), Title: uistate.T("dashboard.staleTaskTitle")})
			return reminded.Receipt, err
		}) {
			return
		}
		// QA CF-28: go to the to-do itself, not just to the list.
		uistate.SetDeepLinkFocus(`[id="` + reminded.TaskID + `"]`)
		nav.Navigate(uistate.RoutePath("/todo"))
	})
	dismiss := ui.UseEvent(func() {
		uistate.ChangeDashboard(func(ctx context.Context, api dashboard.OldAPI) (kernel.Receipt, error) {
			return api.DismissUnconfirmed(ctx)
		})
	})
	return Div(css.Class(tw.Flex, tw.Gap2, tw.Mt2),
		ui.CreateElement(freshUpdateButton, struct{}{}),
		Button(css.Class("btn"), Type("button"), Title(uistate.T("dashboard.remindTitle")), OnClick(remind), uistate.T("dashboard.remind")),
		Button(css.Class("btn"), Type("button"), OnClick(dismiss), uistate.T("action.dismiss")),
	)
}

// freshnessStandingLine states how much of the page's data is confirmed, and how
// much is not, in one sentence.
//
// The counts are in the sentence rather than behind it: "mostly current" alone
// invites the reader to decide for themselves what "mostly" means, and they will
// decide generously.
func freshnessStandingLine(c freshness.Coverage) string {
	switch c.Standing() {
	case freshness.StandingUnknown:
		return ""
	case freshness.StandingCurrent:
		return uistate.T("dashboard.standingCurrent", c.Total)
	case freshness.StandingMostly:
		return uistate.T("dashboard.standingMostly", c.Fresh, c.Total, c.Stale+c.Unconfirmed)
	case freshness.StandingIncomplete:
		return uistate.T("dashboard.standingIncomplete", c.Fresh, c.Total, c.Stale+c.Unconfirmed)
	}
	return uistate.T("dashboard.standingStale", c.Fresh, c.Total)
}

// billsTile lists the next unpaid bills. Bills due within a week are amber.
func billsTile(c widgetrender.RenderCtx) ui.Node {
	pr := uistate.UsePrefs().Get()
	facts := c.Page.Tiles.Bills
	if facts == nil {
		return Fragment()
	}
	body, bodyCls := P(css.Class("empty t-body", tw.TextDim), uistate.T("dashboard.noUpcomingBills")), ""
	if len(facts.Rows) > 0 {
		rows := make([]ui.Node, 0, len(facts.Rows)+1)
		for _, bill := range facts.Rows {
			dueTone := "text-faint"
			if bill.Days <= 7 {
				dueTone = "text-warn"
			}
			rows = append(rows, ui.CreateElement(dashBillRow, dashBillRowProps{
				AcctID: bill.AccountID, Recurring: bill.RecurringID != "", Name: bill.Name,
				DueText: pr.FormatDate(bill.Due), DueTone: dueTone, Amount: fmtMoney(bill.Amount.Neg()),
			}))
		}
		if facts.Total > len(facts.Rows) {
			rows = append(rows, ui.CreateElement(dashViewAllLink, dashViewAllLinkProps{
				Route:  "/bills",
				Label:  uistate.T("dashboard.viewAllBills", facts.Total),
				TestID: "bills-view-all",
			}))
		}
		body = Div(css.Class("t-body", tw.SpaceY25), rows)
		if widgetDisplay(c.Spec, "scroll") != "cap" {
			bodyCls = tw.Fold(tw.OverflowYAuto)
		}
	}
	return uiw.Widget(uiw.WidgetProps{
		ID: "bills", Title: uistate.T("dashboard.upcomingBills"), Draggable: true, Resizable: true, GridColumn: "3 / span 2", GridRow: "6",
		BodyClass: bodyCls, Body: body,
	})
}

// dashViewAllLinkProps configures a quiet trailing "View all N" row in a capped
// dashboard list widget.
type dashViewAllLinkProps struct {
	Route  string
	Label  string
	TestID string
}

// dashViewAllLink is the shared "View all …" row: a small text button that
// navigates to the widget's full page. Own component so its UseEvent hook is
// registered outside any caller loop (CLAUDE.md hooks gotcha).
func dashViewAllLink(p dashViewAllLinkProps) ui.Node {
	nav := router.UseNavigate()
	route := p.Route
	click := ui.UseEvent(func() { nav.Navigate(uistate.RoutePath(route)) })
	return Button(css.Class("dash-view-all"), Type("button"),
		Attr("data-testid", p.TestID),
		Attr("aria-label", p.Label),
		OnClick(click),
		p.Label,
	)
}

// breakdownTile shows where the period's spending went, as a bar and a legend.
func breakdownTile(c widgetrender.RenderCtx) ui.Node {
	facts := c.Page.Tiles.Breakdown
	if facts == nil {
		return Fragment()
	}
	body := P(css.Class("empty t-body", tw.TextDim), uistate.T("dashboard.noSpending"))
	if len(facts.Slices) > 0 {
		tones := []string{"bg-up", "bg-warn", "bg-dim", "bg-down"}
		bar := make([]ui.Node, 0, len(facts.Slices))
		legend := make([]ui.Node, 0, len(facts.Slices))
		from, to := dashPeriodFilterRange(c.Start, c.End)
		names := make([]string, len(facts.Slices))
		for i, slice := range facts.Slices {
			name := slice.Name
			switch {
			case slice.Rest:
				name = uistate.T("dashboard.other")
			case name == "":
				name = uistate.T("dashboard.uncategorized")
			}
			names[i] = name
			tone := tones[i%len(tones)]
			bar = append(bar, Div(ClassStr(tone), Style(map[string]string{"width": fmt.Sprintf("%d%%", slice.Percent)})))
			legend = append(legend, ui.CreateElement(breakdownLegendItem, breakdownLegendProps{
				Label: fmt.Sprintf("%s %d%%", name, slice.Percent), Tone: tone, CategoryIDs: slice.CategoryIDs, From: from, To: to,
			}))
		}
		body = Div(
			Div(css.Class(tw.H25, tw.RoundedFull, tw.OverflowHidden, tw.Flex), bar),
			Div(css.Class("t-caption", tw.Flex, tw.FlexWrap, tw.GapX4, tw.GapY1, tw.Mt3, tw.TextDim), legend),
			// C360: one category has no composition, so say so instead of drawing it.
			If(len(names) == 1, P(css.Class("t-caption", tw.TextFaint, tw.Mt1),
				Attr("data-testid", "breakdown-single"),
				uistate.T("dashboard.breakdownSingle", names[0]))),
		)
	}
	return uiw.Widget(uiw.WidgetProps{
		ID: "breakdown", Title: uistate.T("dashboard.breakdown"), Draggable: true, Resizable: true, GridColumn: "3 / span 2", GridRow: "7",
		Body: Fragment(body, withoutRateNote(facts.Total.Missing)),
	})
}

// isSavingsRate reports whether a formula is the standard savings rate.
func isSavingsRate(formula string) bool {
	if formula == "savings_rate" {
		return true
	}
	schema, _ := widgetcfg.SchemaFor("savings")
	field, ok := schema.FieldByKey("formula")
	return ok && formula == field.Default
}

// savingsRateWidget is the 2×1 Savings rate widget: the share of the period's
// income that wasn't spent, as a big figure and a bar. unknown says why there is no rate, "" when
// there is one.
func savingsRateWidget(ratePct float64, unknown string, cfg widgetcfg.Config, periodLabel string) ui.Node {
	if unknown != "" {
		return uiw.Widget(uiw.WidgetProps{ID: "savings", Title: uistate.T("dashboard.savingsRate"), Draggable: true, Resizable: true, GridColumn: "1 / span 2", GridRow: "7",
			Body: Div(Attr("data-testid", "savings-unavailable"), P(css.Class("fig t-figure-lg", tw.TextDim), "—"), P(css.Class("t-caption", tw.TextDim), unknown))})
	}

	// ratePct is the tile's configurable formula evaluated over the engine surface
	// (default (income−expense)/income·100). Truncate toward zero to match the hero's
	// whole-percent reading (ledger.SavingsRate convention).
	pct := math.Trunc(ratePct)
	if pct == 0 {
		pct = 0
	} // Normalize negative zero to the existing whole-percent display.

	// Widget settings (gear → flip): target savings rate and whether to show the bar.
	target, showBar := 20, true
	if sch, ok := widgetcfg.SchemaFor("savings"); ok {
		if f, ok := sch.FieldByKey("target"); ok {
			target = f.Int(cfg)
		}
		if f, ok := sch.FieldByKey("showBar"); ok {
			showBar = f.Bool(cfg)
		}
	}

	// Tone reflects performance against the user's target: at/above = good,
	// positive-but-short = warning, negative = bad.
	tone, bar := "text-up", "bg-up"
	switch {
	case pct < 0:
		tone, bar = "text-down", "bg-down"
	case pct < float64(target):
		tone, bar = "text-warn", "bg-warn"
	}

	// Name the actual window, not "this period" (C342/C343): this figure is read
	// against /health's savings-rate factor, which averages the last three FULL
	// months — two right answers to the same question, previously with nothing on
	// either to tell them apart.
	window := uistate.T("dashboard.thisPeriod")
	if periodLabel != "" {
		window = periodLabel
	}
	left := Div(
		Div(ClassStr("fig t-figure-lg "+tw.Fold(tw.FontDisplay, tw.LeadingNone)+" "+tw.ColorClass(tone)), fmt.Sprintf("%.0f%%", pct)),
		Div(css.Class("t-caption", tw.TextDim, tw.Mt1), uistate.T("dashboard.savingsSub", target)),
		Div(css.Class("t-caption", tw.TextFaint), Attr("data-testid", "savings-window"), window),
	)
	var right ui.Node = Fragment()
	if showBar {
		right = Div(css.Class(tw.Flex1),
			uiw.ProgressBar(uiw.ProgressBarProps{Percent: int(math.Max(0, math.Min(100, pct))), Tone: bar}),
		)
	}
	body := Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap5), left, right)
	return uiw.Widget(uiw.WidgetProps{
		ID: "savings", Title: uistate.T("dashboard.savingsRate"), Draggable: true, Resizable: true, GridColumn: "1 / span 2", GridRow: "7",
		Body: body,
	})
}

// topHighlightWidget surfaces the single most significant spending change this
// month as a one-line plain-English highlight,
// or a calm "nothing notable" message when there's nothing to flag. It links the
// dashboard to the fuller Spending highlights card on the Insights screen.
func topHighlightWidget(c widgetrender.RenderCtx) ui.Node {
	var body ui.Node
	if c.Page.Tiles.Highlight == nil {
		// A calm month left this card as one dim line in an otherwise-empty tile
		// (UI/UX task #39). The all-clear stays the lead, and the card earns its
		// space with the Insights cross-link its doc-comment always promised —
		// a plain anchor, SPA-intercepted (anchorintercept.go), so this stays a
		// hook-free display widget.
		body = Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap1),
			P(css.Class("t-body", tw.TextDim), uistate.T("dashboard.noHighlights")),
			A(css.Class("btn-link"), Href(uistate.RoutePath("/insights")), Attr("data-testid", "highlight-insights-link"),
				uistate.T("dashboard.noHighlightsLink")),
		)
	} else {
		a := namedAnomaly(*c.Page.Tiles.Highlight)
		body = Div(css.Class(tw.Flex, tw.ItemsStart, tw.Gap2),
			Span(ClassStr("insight-dot "+highlightTone(a)), uiw.Icon(highlightArrow(a), css.Class(tw.W4, tw.H4))),
			Span(css.Class("t-body"), highlightText(a, c.Base)),
		)
	}
	return uiw.Widget(uiw.WidgetProps{
		ID: "highlight", Title: uistate.T("dashboard.highlight"), Draggable: true, Resizable: true,
		GridColumn: "1 / span 4", GridRow: "9", Body: body,
	})
}

// cashFlowTile shows income against spending for the last months, with the net of the last one.
func cashFlowTile(c widgetrender.RenderCtx) ui.Node {
	months := c.Page.Tiles.CashFlow
	if len(months) == 0 {
		return Fragment()
	}
	var highest int64 = 1
	var missing []string
	for _, month := range months {
		highest = max(highest, month.Income.Amount.Amount, month.Spending.Amount.Amount)
		if len(month.Net.Missing) > 0 {
			missing = month.Net.Missing
		}
	}
	height := func(amount money.Money) any {
		percent, _ := money.MulDiv(max(amount.Amount, 0), 100, highest, money.RoundTowardZero)
		return Style(map[string]string{"height": fmt.Sprintf("%d%%", percent)})
	}
	bars := make([]ui.Node, 0, len(months))
	for i, month := range months {
		labelTone := "text-faint"
		if i == len(months)-1 {
			labelTone = "text-fg"
		}
		bars = append(bars, Div(css.Class(tw.Flex, tw.FlexCol, tw.ItemsCenter, tw.Gap15),
			Div(css.Class(tw.Flex, tw.ItemsEnd, tw.Gap1, tw.H14),
				Div(css.Class(tw.W3, tw.BgUp), height(month.Income.Amount)),
				Div(css.Class(tw.W3, tw.BgDown), height(month.Spending.Amount)),
			),
			Span(ClassStr("t-caption "+labelTone), month.Start.Format("Jan")),
		))
	}

	last := months[len(months)-1]
	label, net := last.Start.Format("Jan"), last.Net.Amount
	// R52(a): one sentence that says what the bars mean. It is left out while an exchange rate is
	// missing, because then nothing can be said about the month as a whole.
	netTone, caption, captionTone := "text-up", uistate.T("dashboard.cashFlowEven", label), "text-dim"
	switch {
	case net.IsPositive():
		caption, captionTone = uistate.T("dashboard.cashFlowKept", fmtMoney(net), label), "text-up"
	case net.IsNegative():
		netTone, captionTone = "text-down", "text-down"
		caption = uistate.T("dashboard.cashFlowShort", fmtMoney(net.Neg()), label)
	}
	return uiw.Widget(uiw.WidgetProps{
		ID: "cashflow", Title: uistate.T("dashboard.cashFlow"), Draggable: true, Resizable: true, GridColumn: "1 / span 2", GridRow: "6",
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap2),
			Div(css.Class(tw.Flex, tw.ItemsEnd, tw.Gap5), bars,
				Div(css.Class(tw.MlAuto, tw.TextRight),
					Div(css.Class("t-caption", tw.TextFaint), "net · "+label),
					Div(ClassStr("fig "+tw.Fold(tw.FontDisplay, tw.TextLg)+" "+tw.ColorClass(netTone)), fmtMoney(net)),
				),
			),
			If(last.Net.Complete(), P(ClassStr("t-caption "+tw.ColorClass(captionTone)), Attr("data-testid", "cashflow-caption"), caption)),
			withoutRateNote(missing),
		),
	})
}

// trendTile shows net worth now over its course in the last months.
func trendTile(c widgetrender.RenderCtx) ui.Node {
	facts := c.Page.Tiles.Trend
	if facts == nil {
		return Fragment()
	}
	months, showXAxis := 6, true
	if sch, ok := widgetcfg.SchemaFor("trend"); ok {
		if f, ok := sch.FieldByKey("months"); ok {
			months = f.Int(c.Spec.Settings)
		}
		if f, ok := sch.FieldByKey("showXAxis"); ok {
			showXAxis = f.Bool(c.Spec.Settings)
		}
	}
	net := c.Page.Worth.Net.Amount
	changeLabel, changeTone := "No change", "text-dim"
	switch {
	case facts.Change.IsPositive():
		changeLabel, changeTone = "Up "+fmtMoney(facts.Change), "text-up"
	case facts.Change.IsNegative():
		changeLabel, changeTone = "Down "+fmtMoney(facts.Change.Neg()), "text-down"
	}
	// Plot major units: cents made the axis read "2,000,000" and clip (C16).
	pts := make([]chartspec.Point, len(facts.Points))
	for i, point := range facts.Points {
		// "Jul '26 (so far)" clips at the right edge of the axis, so the current figure is "Now".
		label := uistate.T("dashboard.trendNow")
		if !point.Now {
			label = trendPointLabel(point.Day, months)
		}
		pts[i] = chartspec.Point{X: float64(i), Y: majorUnits(point.Amount), Label: label}
	}
	yFmt := ".3~s" // compact SI w/ enough precision to keep narrow-range ticks distinct, e.g. "21.4k"
	if currency.Symbol(net.Currency) == "$" {
		yFmt = "$.3~s" // "$21.4k" for dollar currencies
	}
	spec := chartspec.Spec{
		Kind:   chartspec.Area,
		Series: []chartspec.Series{{Name: uistate.T("dashboard.netWorth"), Points: pts}}, // empty Color → theme accent
		X:      chartspec.Axis{Label: uistate.T("dashboard.axisTime")},
		Y:      chartspec.Axis{Format: yFmt},
	}
	if !showXAxis {
		spec.X.Format = "hidden"
	}
	body := Div(css.Class("trend-body"),
		Div(css.Class("trend-head"),
			Div(css.Class("trend-figure fig t-figure", tw.FontDisplay), fmtMoney(net)),
			Div(css.Class("trend-standard t-caption", tw.TextDim), trendWindowLabel(months)),
		),
		Div(css.Class("trend-expanded"),
			Div(css.Class("trend-stat"),
				Span(css.Class("t-caption", tw.TextFaint), uistate.T("dashboard.trendChange")),
				Span(ClassStr("fig t-body "+changeTone), Attr("data-testid", "dashboard-trend-delta"), changeLabel),
			),
			Div(css.Class("trend-stat"),
				Span(css.Class("t-caption", tw.TextFaint), uistate.T("dashboard.trendRange")),
				Span(css.Class("fig t-body", tw.TextDim), Attr("data-testid", "dashboard-trend-range"), fmtMoney(facts.Low)+" - "+fmtMoney(facts.High)),
			),
		),
		uiw.Chart(uiw.ChartProps{
			Spec:   spec,
			Height: "100%",
			Class:  "trend-chart",
			Label:  uistate.T("dashboard.netWorthChartLabel", fmtMoney(net)),
		}),
		withoutRateNote(facts.Missing),
	)
	return uiw.Widget(uiw.WidgetProps{
		ID: "trend", Title: uistate.T("dashboard.netWorthTrend"), Draggable: true, Resizable: true, GridColumn: "4", GridRow: "3 / span 2",
		BodyClass: tw.Fold(tw.Flex, tw.FlexCol, tw.MinH0), Body: body,
	})
}

type emptyAddProps struct {
	Message string
	Label   string
	Path    string
}

// emptyAddCTA renders a dashboard widget's empty state with an in-context "add"
// button that routes to the relevant screen, so a user can create data from the
// dashboard instead of hunting for the screen (C23). Its own component so the
// navigate hook stays at a stable position.
func emptyAddCTA(props emptyAddProps) ui.Node {
	nav := router.UseNavigate()
	path := props.Path
	return Div(css.Class("empty t-body", tw.TextDim, tw.Flex, tw.FlexCol, tw.ItemsStart, tw.Gap2),
		Span(props.Message),
		Button(css.Class("btn btn-primary"), Type("button"), OnClick(func() { nav.Navigate(uistate.RoutePath(path)) }), props.Label),
	)
}

func trendWindowLabel(months int) string {
	if months >= 24 && months%12 == 0 {
		return fmt.Sprintf("%d years", months/12)
	}
	if months == 12 {
		return "1 year"
	}
	return fmt.Sprintf("%d months", months)
}

func trendPointLabel(t time.Time, months int) string {
	if months > 36 {
		if t.Month() == time.January {
			return t.Format("2006")
		}
		return t.Format("Jan '06")
	}
	return t.Format("Jan '06")
}

// accountsTile is a grid of account balances. Money owed is red.
func accountsTile(c widgetrender.RenderCtx) ui.Node {
	facts := c.Page.Tiles.Accounts
	if facts == nil {
		return Fragment()
	}
	var body ui.Node
	bodyCls := ""
	if len(facts.Rows) == 0 {
		body = ui.CreateElement(emptyAddCTA, emptyAddProps{Message: uistate.T("dashboard.noAccountsYet"), Label: uistate.T("dashboard.addAccount"), Path: "/accounts"})
	} else {
		cells := make([]ui.Node, 0, len(facts.Rows))
		for _, row := range facts.Rows {
			tone := ""
			if row.Balance.IsNegative() {
				tone = "text-down"
			}
			cells = append(cells, ui.CreateElement(dashAcctCell, dashAcctCellProps{
				AcctID: row.ID, Name: row.Name, Balance: fmtMoney(row.Balance), Tone: tone,
			}))
		}
		body = Div(css.Class("t-body", tw.Grid, tw.GridCols3, tw.Gap4), cells)
		if widgetDisplay(c.Spec, "scroll") != "cap" {
			bodyCls = tw.Fold(tw.OverflowYAuto)
		}
	}
	return uiw.Widget(uiw.WidgetProps{
		ID: "accounts", Title: uistate.T("nav.accounts"), Draggable: true, Resizable: true, GridColumn: "3 / span 2", GridRow: "5",
		BodyClass: bodyCls, Body: body,
	})
}

// todoWidget shows the next to-dos, overdue ones first, dot-toned by priority.
func todoWidget(c widgetrender.RenderCtx) ui.Node {
	facts := c.Page.Tiles.Tasks
	if facts == nil {
		return Fragment()
	}
	var body ui.Node
	if len(facts.Rows) == 0 {
		body = ui.CreateElement(emptyAddCTA, emptyAddProps{Message: uistate.T("dashboard.nothingToDo"), Label: uistate.T("dashboard.addTodo"), Path: "/todo"})
	} else {
		rows := make([]ui.Node, 0, len(facts.Rows)+1)
		for _, row := range facts.Rows {
			rows = append(rows, ui.CreateElement(dashTaskRow, dashTaskRowProps{Task: row.Task, Overdue: row.Overdue}))
		}
		if facts.More > 0 {
			rows = append(rows, ui.CreateElement(todoMoreLink, todoMoreProps{N: facts.More}))
		}
		body = Div(
			P(css.Class("t-caption", tw.TextDim, tw.Mb2), uistate.T("dashboard.todoProgress", facts.Open, facts.Done)),
			Div(css.Class("t-body", tw.SpaceY15), rows),
		)
	}
	return uiw.Widget(uiw.WidgetProps{
		ID: "todo", Title: uistate.T("nav.todo"), Draggable: true, Resizable: true, GridColumn: "2", GridRow: "5",
		Body: body,
	})
}

type dashTaskRowProps struct {
	Task    domain.Task
	Overdue bool
}

// dashTaskRow renders one dashboard To-do row with an inline complete checkbox and
// a title that drills into /todo. Its own component so the toggle/nav hooks stay
// at stable positions across the list (the On* loop gotcha).
func dashTaskRow(props dashTaskRowProps) ui.Node {
	t := props.Task
	nav := router.UseNavigate()
	done := t.Status == domain.StatusDone

	toggle := ui.UseEvent(func() {
		if problem := setTaskDone(t.ID, !done); problem != "" {
			uistate.PostNotice(problem, true)
		}
	})
	// QA CF-28: drilling from a dashboard row scrolls to and pulses THAT task on
	// /todo (the deep-link flash), instead of dropping the user at an unfocused list.
	openTodo := ui.UseEvent(func() {
		uistate.SetDeepLinkFocus(`[id="` + t.ID + `"]`)
		nav.Navigate(uistate.RoutePath("/todo"))
	})

	dotTone, prio := "text-faint", "Low priority"
	var dotContent any = "○"
	switch t.Priority {
	case domain.PriorityHigh:
		dotTone, dotContent, prio = "text-warn", uiw.Icon(icon.AlertTriangle, css.Class(tw.W4, tw.H4, tw.ShrinkO)), "High priority"
	case domain.PriorityMedium:
		dotTone, dotContent, prio = "text-dim", "●", "Medium priority"
	}
	titleCls := tw.Fold(tw.Flex1, tw.TextLeft, tw.Truncate)
	if done {
		titleCls += " " + tw.Fold(tw.LineThrough, tw.TextFaint)
	} else if props.Overdue {
		titleCls += " " + tw.Fold(tw.TextDown)
	}
	checkLabel := uistate.T("dashboard.todoComplete", t.Title)
	return Div(css.Class(tw.Flex, tw.Gap2, tw.ItemsCenter),
		Button(css.Class("dash-check"), Type("button"), Attr("role", "checkbox"), Attr("aria-checked", boolStr(done)),
			Attr("aria-label", checkLabel), Attr("title", checkLabel), OnClick(toggle),
			Text(checkGlyph(done))),
		// role="img" lets the aria-label apply — a generic span may not carry one
		// (axe aria-prohibited-attr, #67).
		Span(ClassStr(dotTone), Attr("role", "img"), Attr("title", prio), Attr("aria-label", prio), dotContent),
		Button(ClassStr("dash-task "+titleCls), Type("button"), OnClick(openTodo), t.Title),
	)
}

func checkGlyph(done bool) string {
	if done {
		return "☑"
	}
	return "☐"
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

type todoMoreProps struct{ N int }

// todoMoreLink is the "+N more →" footer linking to the full To-do screen (no
// silent truncation). Its own component for a stable nav hook.
func todoMoreLink(props todoMoreProps) ui.Node {
	nav := router.UseNavigate()
	open := ui.UseEvent(func() { nav.Navigate(uistate.RoutePath("/todo")) })
	return Button(css.Class("t-caption", tw.TextDim, tw.HoverTextFg, tw.Mt1), Type("button"), OnClick(open),
		uistate.T("dashboard.todoMore", props.N))
}

// goalsWidget is the 1×1 Goals widget: one goal's progress (% + saved / target)
// via internal/goals. By default it features the first goal; configurably it can
// feature the goal nearest completion, and the target-date caption is optional.
func goalsWidget(c widgetrender.RenderCtx) ui.Node {
	pr := uistate.UsePrefs().Get()
	facts := c.Page.Tiles.Goals
	if facts == nil {
		return Fragment()
	}
	showDate := true
	if sch, ok := widgetcfg.SchemaFor("goals"); ok {
		if f, ok := sch.FieldByKey("showDate"); ok {
			showDate = f.Bool(c.Spec.Settings)
		}
	}
	if facts.Featured == nil {
		return uiw.Widget(uiw.WidgetProps{
			ID: "goals", Title: uistate.T("nav.goals"), Draggable: true, Resizable: true, GridColumn: "1", GridRow: "5",
			Body: ui.CreateElement(emptyAddCTA, emptyAddProps{Message: uistate.T("dashboard.noGoalsYet"), Label: uistate.T("dashboard.addGoal"), Path: "/goals"}),
		})
	}
	g, evaluation := facts.Featured.Goal, facts.Featured.Evaluation
	// Coverage % (saved + set aside) is the SAME figure /goals headlines, so the two
	// surfaces tell one story instead of the widget showing only cash-in-hand. The
	// breakdown sub-line keeps the saved-vs-earmarked split honest.
	cov := evaluation.Progress.Percent
	if g.IsFinancial() && evaluation.Err == nil {
		cov = evaluation.Coverage.CoveragePercent
	}
	caption := fmt.Sprintf("%d%%", cov)
	if evaluation.Err != nil {
		caption = uistate.T("calculation.unavailable")
	}
	if showDate && !g.TargetDate.IsZero() {
		caption += " · by " + pr.FormatDate(g.TargetDate)
	}
	var metaLine string
	switch {
	case evaluation.Err != nil:
		metaLine = uistate.T("dashboard.goalUnavailable")
	case !g.IsFinancial():
		metaLine = uistate.T("dashboard.goalNonFinancialProgress", evaluation.Progress.Done, evaluation.Progress.Total)
	case evaluation.Coverage.SetAside.Amount > 0:
		metaLine = uistate.T("dashboard.goalSavedSetAside", fmtMoney(evaluation.Coverage.Saved), fmtMoney(evaluation.Coverage.SetAside), fmtMoney(g.TargetAmount))
	default:
		metaLine = uistate.T("dashboard.goalSavedOf", fmtMoney(evaluation.Coverage.Saved), fmtMoney(g.TargetAmount))
	}
	var progressBar ui.Node = Fragment()
	if evaluation.Err == nil {
		progressBar = uiw.ProgressBar(uiw.ProgressBarProps{Percent: cov, Tone: "bg-up", Class: "mt-2"})
	}
	body := Div(
		Div(css.Class("t-body", tw.Flex, tw.JustifyBetween),
			Span(css.Class(tw.TextDim), uistate.T("goals.progressLabel")),
			Span(css.Class("fig t-body", tw.FontDisplay), caption),
		),
		progressBar,
		Div(css.Class("t-caption", tw.TextDim, tw.Mt15), metaLine),
	)
	return uiw.Widget(uiw.WidgetProps{
		ID: "goals", Title: uistate.T("dashboard.goalPrefix", g.Name), Draggable: true, Resizable: true, GridColumn: "1", GridRow: "5",
		Body: body,
	})
}

// budgetsTile shows each budget's progress, coloured by how near it is to its limit.
func budgetsTile(c widgetrender.RenderCtx) ui.Node {
	facts := c.Page.Tiles.Budgets
	if facts == nil {
		return Fragment()
	}
	var body ui.Node
	bodyCls := ""
	switch {
	case facts.Total == 0:
		body = ui.CreateElement(emptyAddCTA, emptyAddProps{Message: uistate.T("dashboard.noBudgetsYet"), Label: uistate.T("dashboard.addBudget"), Path: "/budgets"})
	case len(facts.Rows) == 0 && len(facts.Unavailable) == 0:
		// There are budgets, but none of those the tile is set to show.
		body = P(css.Class("empty t-body", tw.TextDim), uistate.T("dashboard.noBudgetAlerts"))
	default:
		rows := make([]ui.Node, 0, len(facts.Rows)+1)
		for _, row := range facts.Rows {
			tone, bar := "text-dim", "bg-up"
			switch row.State {
			case budgeting.StateNear:
				tone, bar = "text-warn", "bg-warn"
			case budgeting.StateOver:
				tone, bar = "text-down", "bg-down"
			}
			rows = append(rows, ui.CreateElement(dashBudgetRow, dashBudgetRowProps{
				ID: row.ID, Label: row.Name, Percent: row.Percent, Tone: tone, Bar: bar, Over: row.State == budgeting.StateOver,
			}))
		}
		if len(facts.Unavailable) > 0 {
			rows = append(rows, P(css.Class("t-caption"), Attr("role", "note"), Attr("data-testid", "budgets-unavailable"),
				uistate.T("dashboard.budgetsUnavailable", strings.Join(facts.Unavailable, ", "))))
		}
		body = Div(css.Class("t-body", tw.SpaceY4), rows)
		if widgetDisplay(c.Spec, "scroll") != "cap" {
			bodyCls = tw.Fold(tw.OverflowYAuto)
		}
	}
	return uiw.Widget(uiw.WidgetProps{
		ID: "budgets", Title: uistate.T("nav.budgets"), Draggable: true, Resizable: true,
		GridColumn: "3", GridRow: "3 / span 2", BodyClass: bodyCls, Body: body,
	})
}

// recentTile is a compact table of the latest transactions. Dates read "Jan 2" so that they fit on
// one line.
func recentTile(c widgetrender.RenderCtx) ui.Node {
	var body ui.Node
	bodyCls := tw.Fold(tw.OverflowHidden)
	if len(c.Page.Tiles.Recent) == 0 {
		body = P(css.Class("empty t-body", tw.TextDim), uistate.T("dashboard.noTransactions"))
	} else {
		rows := make([]ui.Node, 0, len(c.Page.Tiles.Recent))
		for _, txn := range c.Page.Tiles.Recent {
			rows = append(rows, ui.CreateElement(dashRecentRow, dashRecentRowProps{
				TxnID: txn.ID, Date: txn.Date.UTC().Format("Jan 2"), Desc: txn.Desc,
				Amount: fmtMoney(txn.Amount), AmtTone: figTone(txn.Amount),
			}))
		}
		switch widgetDisplay(c.Spec, "page") {
		case "page":
			body = ui.CreateElement(pagedList, pagedListProps{Rows: rows, PageSize: atoiOr(c.Spec.Settings["count"], 6), AsTable: true})
		case "scroll":
			body = Table(css.Class("t-body", tw.WFull), Tbody(rows))
			bodyCls = tw.Fold(tw.OverflowYAuto)
		default: // cap
			body = Table(css.Class("t-body", tw.WFull), Tbody(rows))
		}
	}
	return uiw.Widget(uiw.WidgetProps{
		ID: "recent", Title: uistate.T("dashboard.recent"), Draggable: true, Resizable: true,
		GridColumn: "1 / span 2", GridRow: "3 / span 2", BodyClass: bodyCls,
		Body: body,
	})
}

// DashboardLayoutControls renders the dashboard layout manager — the Custom/Auto
// mode selector (C24) and a Reset-layout action — for the Settings modal. Custom
// keeps your hand-arranged order; the auto modes reorder the tiles (sizes stay as
// you set them). Switching to Custom bakes the current auto order in so nothing
// jumps. It lived in a wasted full-width header cell on the dashboard; it now
// lives in Settings so the canvas is all widgets.
func DashboardLayoutControls() ui.Node {
	mode := uistate.UseDashboard().Order
	reset := func() {
		uistate.ChangeDashboard(func(ctx context.Context, api dashboard.OldAPI) (kernel.Receipt, error) { return api.Reset(ctx) })
	}
	onMode := ui.UseEvent(func(e ui.Event) {
		order := dashlayout.Mode(e.GetValue())
		uistate.ChangeDashboard(func(ctx context.Context, api dashboard.OldAPI) (kernel.Receipt, error) {
			return api.SetOrder(ctx, order)
		})
	})
	return Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap3, tw.FlexWrap),
		Select(css.Class("rstep t-caption"), Attr("title", uistate.T("dashboard.layoutMode")), OnChange(onMode),
			Option(Value(string(dashlayout.ModeCustom)), SelectedIf(mode == dashlayout.ModeCustom), uistate.T("dashboard.layoutCustom")),
			Option(Value(string(dashlayout.ModeAutoDefault)), SelectedIf(mode == dashlayout.ModeAutoDefault), uistate.T("dashboard.layoutAutoDefault")),
			Option(Value(string(dashlayout.ModeAutoImportance)), SelectedIf(mode == dashlayout.ModeAutoImportance), uistate.T("dashboard.layoutAutoImportance")),
		),
		Button(css.Class("data-btn"), Type("button"), OnClick(reset), uistate.T("dashboard.reset")),
	)
}

// spanOf returns the intrinsic column/row span of the widget with the given id
// in the current layout, defaulting to 1×1 when absent. The attention widget uses
// it to choose how much detail to render (responsive-by-span).
func spanOf(items []dashlayout.Item, id string) (col, row int) {
	for _, it := range items {
		if it.ID == id {
			c, r := it.ColSpan, it.RowSpan
			if c < 1 {
				c = 1
			}
			if r < 1 {
				r = 1
			}
			return c, r
		}
	}
	return 1, 1
}

// attentionWidget is the headline "Needs attention" digest: the urgent, act-now
// signals (bills due soon, near/over budgets, stale balances, overdue &
// high-priority to-dos, the biggest spending spike), ranked by the pure
// internal/attention package under the widget's gear/flip settings. It is
// responsive-by-span: at 1×1 it shows the single most-urgent item plus a count;
// wider/taller it shows more. Default placement is 4×1 at the top of the grid.
func attentionWidget(items []attention.Item, base string, spanCol, spanRow int) ui.Node {
	var body ui.Node
	switch {
	case len(items) == 0:
		body = P(css.Class("t-body", tw.TextUp), uistate.T("dashboard.attentionClear"))
	case spanCol < 2 && spanRow < 2:
		// Compact 1×1: the single most-urgent item, plus a count of the rest.
		rows := []ui.Node{ui.CreateElement(attentionRow, attentionRowProps{Item: items[0], Base: base})}
		if crit, warn := attention.Counts(items); crit+warn > 1 {
			rows = append(rows, P(css.Class("t-caption", tw.TextDim, tw.Mt1), uistate.T("dashboard.attentionMore", crit+warn-boolToInt(items[0].Severity >= attention.SeverityWarning))))
		}
		body = Div(css.Class("attention-list"), rows)
	default:
		// #76: money actions and household chores read as different jobs — when both
		// are present, group them under quiet micro-labels instead of interleaving
		// "Pay the card" with "Replace the air filters". One group alone renders
		// flat, exactly as before.
		fin := make([]attention.Item, 0, len(items))
		chores := make([]attention.Item, 0, 2)
		for _, it := range items {
			if it.Household {
				chores = append(chores, it)
			} else {
				fin = append(fin, it)
			}
		}
		rowsOf := func(group []attention.Item) []ui.Node {
			rows := make([]ui.Node, 0, len(group))
			for _, it := range group {
				rows = append(rows, ui.CreateElement(attentionRow, attentionRowProps{Item: it, Base: base}))
			}
			return rows
		}
		// Wide-and-short (e.g. the default 4×1) flows items as wrapping chips; any
		// layout with height stacks them as a list.
		cls := "attention-list"
		if spanRow < 2 {
			cls = "attention-chips"
		}
		switch {
		case len(fin) > 0 && len(chores) > 0:
			body = Div(css.Class("attention-groups"),
				Div(css.Class("attn-group"),
					Span(css.Class("attn-group-label"), Attr("data-testid", "attn-money"), uistate.T("dashboard.attnMoney")),
					Div(ClassStr(cls), rowsOf(fin)),
				),
				Div(css.Class("attn-group"),
					Span(css.Class("attn-group-label"), Attr("data-testid", "attn-household"), uistate.T("dashboard.attnHousehold")),
					Div(ClassStr(cls), rowsOf(chores)),
				),
			)
		default:
			body = Div(ClassStr(cls), rowsOf(items))
		}
	}

	return uiw.Widget(uiw.WidgetProps{
		ID: "attention", Title: uistate.T("dashboard.attention"), Draggable: true, Resizable: true,
		GridColumn: "1 / span 4", GridRow: "1", Body: body,
	})
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// digestCap is the most cross-page insights the digest widget shows inline.
// Kept small so the widget is glanceable, not a wall — the full set lives on /smart.
const digestCap = 3

// smartDigestWidget is the "Smart digest" dashboard widget: a compact, cross-page
// glance at the top active insights from all enabled Free engines. Gated by
// AffordanceWidget (Standard density), so it only appears when the user's density
// dial permits dashboard widgets. Strictly additive: if no features are enabled or
// no insights are active, it renders the neutral empty hint rather than nothing,
// so the tile still makes sense in the widget manager. Returns a full bento tile.
var dashSmartDigestCache = newViewCache[[]smart.Insight](8)

func smartDigestWidget(app *appstate.App) ui.Node {
	pr := uistate.UsePrefs().Get()
	settings := uistate.LoadSmartSettings()

	const widgetID = "smart-digest"

	if !settings.DensityOrDefault().Shows(smart.AffordanceWidget) {
		return uiw.Widget(uiw.WidgetProps{
			ID: widgetID, Title: uistate.T("smart.digestTitle"), Draggable: true, Resizable: true,
			GridColumn: "1 / span 2", GridRow: "10",
			Body: P(css.Class("empty t-body", tw.TextDim), uistate.T("smart.digestEmpty")),
		})
	}

	digestKey := fmt.Sprintf("%s|%d|%s|%s|%v", revKey(app), pr.WeekStartWeekday(), time.Now().Format(dateutil.Layout), uistate.ActiveLanguage(), settings)
	all := memoByRev(dashSmartDigestCache, digestKey, func() []smart.Insight {
		res := smartSessionAt(app, pr.WeekStartWeekday(), time.Now()).Run(settings)
		if len(res) > digestCap {
			res = res[:digestCap]
		}
		return res
	})

	var body ui.Node
	if len(all) == 0 {
		body = P(css.Class("empty t-body", tw.TextDim), uistate.T("smart.digestEmpty"))
	} else {
		body = Div(css.Class("t-body", tw.Flex, tw.FlexCol),
			Attr("data-testid", "smart-digest-list"),
			smartDigestList(all),
		)
	}
	return uiw.Widget(uiw.WidgetProps{
		ID: widgetID, Title: uistate.T("smart.digestTitle"), Draggable: true, Resizable: true,
		GridColumn: "1 / span 2", GridRow: "10",
		// Scroll within the tile if the digest has more insights than fit, so content
		// never overflows the bento cell.
		BodyClass: tw.Fold(tw.OverflowYAuto),
		Body:      body,
	})
}

// attentionRowProps configures one attention digest row.
type attentionRowProps struct {
	Item attention.Item
	Base string
}

// attentionRow renders one urgent item as a clickable line — a severity dot, the
// plain-English detail, and (when one exists) a deep link that navigates to the
// item's screen and scrolls to it. Its own component so the navigate hook stays
// at a stable position across the list.
func attentionRow(props attentionRowProps) ui.Node {
	nav := router.UseNavigate()
	it := props.Item
	open := func() {
		if it.Route == "" {
			return
		}
		nav.Navigate(uistate.RoutePath(it.Route))
		if it.AnchorID != "" {
			scrollToID(it.AnchorID)
		}
	}
	return Button(ClassStr("attention-item "+attentionTone(it.Severity)), Type("button"), OnClick(open),
		Attr("title", uistate.T("dashboard.attentionOpen")),
		Span(css.Class("attention-dot"), Attr("aria-hidden", "true"), attentionGlyph(it.Severity)),
		Span(css.Class("attention-text"), attentionText(it, props.Base)),
	)
}

// attentionText renders the plain-English line for an item from its structured
// fields, localizing at the edge.
func attentionText(it attention.Item, base string) string {
	switch it.Kind {
	case attention.KindBill:
		when := uistate.T("dashboard.attentionDueToday")
		switch {
		case it.Days == 1:
			when = uistate.T("dashboard.attentionDueTomorrow")
		case it.Days > 1:
			when = uistate.T("dashboard.attentionDueInDays", it.Days)
		}
		return uistate.T("dashboard.attentionBill", it.Label, when, fmtMoney(it.Amount))
	case attention.KindBudget:
		if it.Severity >= attention.SeverityCritical {
			return uistate.T("dashboard.attentionBudgetOver", it.Label, it.Pct)
		}
		return uistate.T("dashboard.attentionBudgetNear", it.Label, it.Pct)
	case attention.KindStale:
		return uistate.T("dashboard.attentionStale", it.Label, it.Days)
	case attention.KindTask:
		if it.Severity >= attention.SeverityCritical {
			return uistate.T("dashboard.attentionTaskOverdue", it.Label, plural(it.Days, "day"))
		}
		return uistate.T("dashboard.attentionTaskHigh", it.Label)
	case attention.KindSpending:
		if it.Anomaly != nil {
			return highlightText(namedAnomaly(*it.Anomaly), base)
		}
	}
	return it.Label
}

func attentionTone(s attention.Severity) string {
	switch s {
	case attention.SeverityCritical:
		return "is-critical"
	case attention.SeverityWarning:
		return "is-warning"
	default:
		return "is-info"
	}
}

func attentionGlyph(s attention.Severity) ui.Node {
	switch s {
	case attention.SeverityCritical:
		return uiw.Icon(icon.AlertTriangle, css.Class(tw.W4, tw.H4, tw.ShrinkO))
	case attention.SeverityWarning:
		return Text("●")
	default:
		return Text("○")
	}
}

// plural renders a count with a singular/plural noun, e.g. "1 deposit" or
// "3 deposits".
// The rule itself lives in textutil, where it is unit-tested on native Go: bare
// "+s" produced "11 categorys" in the Auto-budget headings (C593), and a
// pluralisation rule is exactly the kind of pure string logic that has no
// business being untestable inside a wasm-only view file.
func plural(n int, singular string) string { return textutil.Plural(n, singular) }

// kpiBody renders a KPI tile's body: a large accounting figure with a small
// subline. figTone/subTone are color classes (e.g. "text-up", "text-dim").
func kpiBody(figure, figTone, subline, subTone string) ui.Node {
	return Div(
		Div(ClassStr("fig t-figure "+tw.Fold(tw.FontDisplay, tw.LeadingTight)+" "+tw.ColorClass(figTone)),
			Attr("data-countup", ""), figure),
		// Keep the sub-label to one line (ellipsis if too narrow) so a long caption
		// never wraps and breaks the KPI baseline across the tile row.
		Div(ClassStr("t-caption "+tw.Fold(tw.Pt15, tw.Truncate)+" "+tw.ColorClass(subTone)), Attr("title", subline), subline),
	)
}

// kpiBodyHero renders the visual-hero variant of a KPI tile body: a larger
// figure (t-figure-lg) so the headline number draws the eye first. Used for
// Net Worth, the most important single number on the dashboard (L33).
func kpiBodyHero(figure, figTone, subline, subTone string) ui.Node {
	return Div(
		Div(ClassStr("fig t-figure-lg "+tw.Fold(tw.FontDisplay, tw.LeadingTight)+" "+tw.ColorClass(figTone)),
			Attr("data-countup", ""), figure),
		// One-line sub (ellipsis if too narrow; full text on hover), matching kpiBody.
		Div(ClassStr("t-caption "+tw.Fold(tw.Pt15, tw.Truncate)+" "+tw.ColorClass(subTone)), Attr("title", subline), subline),
	)
}

// dashBudgetRowProps configures one budget row in the dashboard budgets widget.
// drillCategorySet expands root category IDs into the comma-joined set of
// themselves plus every descendant, sorted for a deterministic filter value.
// The spending breakdown aggregates by root; the ledger filter matches exact
// category IDs — the drill has to bridge that.
func drillCategorySet(rootIDs []string) string {
	app := appstate.Default
	if app == nil {
		return strings.Join(rootIDs, ",")
	}
	set := categorytree.DescendantsOfAll(app.Categories(), rootIDs)
	if len(set) == 0 {
		return strings.Join(rootIDs, ",")
	}
	ids := make([]string, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return strings.Join(ids, ",")
}

// dashPeriodFilterRange converts a widget's [start, end) period window into
// the inclusive From/To date strings the transactions filter speaks, so a
// dashboard drill lands on exactly the transactions the widget summed.
func dashPeriodFilterRange(start, end time.Time) (from, to string) {
	return start.Format(dateutil.Layout), end.AddDate(0, 0, -1).Format(dateutil.Layout)
}

// breakdownLegendProps carries one spending-breakdown legend entry.
type breakdownLegendProps struct {
	Label string
	Tone  string // dot tone class, e.g. "bg-up"
	// CategoryIDs are what the slice adds up, subcategories included; the empty id is spending
	// without a category.
	CategoryIDs []string
	From, To    string // the period, inclusive filter dates
}

// breakdownLegendItem is one clickable legend entry on the Spending breakdown:
// it opens /transactions filtered to this segment's category (or the
// uncategorized set, or the collapsed tail) within the widget's own period
// window — the parity scan's "every visualization routes to the exact
// contributing transactions". Own component for its hooks (loop gotcha).
func breakdownLegendItem(p breakdownLegendProps) ui.Node {
	nav := router.UseNavigate()
	filterAtom := uistate.UseTxFilter()
	click := ui.UseEvent(func() {
		f := uistate.TxFilter{From: p.From, To: p.To}
		// The filter cannot ask for some categories and for none in one go, so the rest opens
		// without the spending that has no category.
		switch named := slices.DeleteFunc(slices.Clone(p.CategoryIDs), func(id string) bool { return id == "" }); len(named) {
		case 0:
			f.Uncategorized = true
		case 1:
			f.Category = named[0]
		default:
			f.Categories = strings.Join(named, ",")
		}
		f = f.Normalize()
		filterAtom.Set(f)
		uistate.PersistTxFilter(f)
		nav.Navigate(uistate.RoutePath("/transactions"))
	})
	return Button(css.Class("dash-drill", tw.Flex, tw.ItemsCenter, tw.Gap15),
		Type("button"),
		Attr("title", uistate.T("dashboard.legendDrillTitle")),
		OnClick(click),
		Span(ClassStr(tw.Fold(tw.W2, tw.H2, tw.RoundedFull)+" "+tw.ColorClass(p.Tone))),
		Span(p.Label),
	)
}

// dashBillRowProps carries one Upcoming-bills row to its clickable component.
type dashBillRowProps struct {
	AcctID    string // the debt the bill pays, or the account a repeating payment comes from
	Recurring bool
	Name      string
	DueText   string
	DueTone   string
	Amount    string
}

// dashBillRow makes an upcoming bill actionable: an account-backed bill jumps
// to that account's row on /accounts (flashed); a recurring-only item opens
// /recurring. Own component for its hooks (loop gotcha).
func dashBillRow(p dashBillRowProps) ui.Node {
	nav := router.UseNavigate()
	click := ui.UseEvent(func() {
		if p.Recurring {
			nav.Navigate(uistate.RoutePath("/recurring"))
			return
		}
		uistate.SetDeepLinkFocus(`[data-testid="acct-row-` + p.AcctID + `"]`)
		nav.Navigate(uistate.RoutePath("/accounts"))
	})
	return Button(css.Class("dash-drill", tw.Flex, tw.JustifyBetween, tw.WFull, tw.TextLeft),
		Type("button"),
		Attr("title", uistate.T("dashboard.billDrillTitle", p.Name)),
		OnClick(click),
		Span(p.Name),
		Span(ClassStr(p.DueTone), p.DueText),
		Span(css.Class("fig", tw.FontDisplay, tw.TextDown, tw.W24, tw.TextRight), p.Amount),
	)
}

// dashAcctCellProps carries one Accounts-widget balance cell.
type dashAcctCellProps struct {
	AcctID  string
	Name    string
	Balance string
	Tone    string
}

// dashAcctCell is one clickable account balance on the Accounts widget: it
// jumps to that account's row on /accounts (flashed). Own component (loop gotcha).
func dashAcctCell(p dashAcctCellProps) ui.Node {
	nav := router.UseNavigate()
	click := ui.UseEvent(func() {
		uistate.SetDeepLinkFocus(`[data-testid="acct-row-` + p.AcctID + `"]`)
		nav.Navigate(uistate.RoutePath("/accounts"))
	})
	return Button(css.Class("dash-drill", tw.TextLeft),
		Type("button"),
		Attr("title", uistate.T("dashboard.acctDrillTitle", p.Name)),
		OnClick(click),
		Div(css.Class(tw.TextDim), p.Name),
		Div(ClassStr("fig t-body "+tw.Fold(tw.FontDisplay, tw.Mt05)+" "+tw.ColorClass(p.Tone)), p.Balance),
	)
}

// dashRecentRowProps carries one Recent-transactions row.
type dashRecentRowProps struct {
	TxnID   string
	Date    string
	Desc    string
	Amount  string
	AmtTone string
}

// dashRecentRow is one clickable recent transaction: it opens the ledger
// searched to that transaction's payee/description (the notification deep-link
// convention), so the row lands beside its siblings. Own component (loop gotcha).
func dashRecentRow(p dashRecentRowProps) ui.Node {
	nav := router.UseNavigate()
	filterAtom := uistate.UseTxFilter()
	click := ui.UseEvent(func() {
		f := uistate.TxFilter{}
		if label := notifyTxnSearchLabel(p.TxnID); label != "" {
			f.Text = label
		}
		f = f.Normalize()
		filterAtom.Set(f)
		uistate.PersistTxFilter(f)
		nav.Navigate(uistate.RoutePath("/transactions"))
	})
	return Tr(css.Class("dash-drill-row", tw.BorderB, tw.BorderLine70),
		Attr("role", "link"),
		Attr("tabindex", "0"),
		Attr("title", uistate.T("dashboard.recentDrillTitle")),
		OnClick(click),
		Td(css.Class("fig", tw.Py25, tw.TextDim, tw.W16, tw.Truncate), p.Date),
		Td(css.Class(tw.Py25), p.Desc),
		Td(ClassStr("fig "+tw.Fold(tw.Py25, tw.TextRight, tw.FontDisplay)+" "+tw.ColorClass(p.AmtTone)), p.Amount),
	)
}

type dashBudgetRowProps struct {
	ID      string // budget id — the drill lands on budget-card-<id> on /budgets
	Label   string
	Percent int
	Tone    string // color class for the figure, e.g. "text-down"
	Bar     string // progress bar tone class, e.g. "bg-down"
	Over    bool   // true when the budget is over-limit (drives the drill link)
}

// dashBudgetRow renders one budget progress row in the dashboard budgets
// widget. When the budget is over its limit the row is a button that navigates
// to /budgets so the user can act immediately. Its own component so the
// navigate hook stays at a stable position across the variable-length list
// (the On* loop gotcha).
func dashBudgetRow(props dashBudgetRowProps) ui.Node {
	nav := router.UseNavigate()
	openBudgets := ui.UseEvent(func() {
		if props.ID != "" {
			uistate.SetDeepLinkFocus(`[data-testid="budget-card-` + props.ID + `"]`)
		}
		nav.Navigate(uistate.RoutePath("/budgets"))
	})

	header := Div(css.Class(tw.Flex, tw.JustifyBetween),
		Span(props.Label),
		Span(ClassStr("fig "+tw.Fold(tw.FontDisplay)+" "+tw.ColorClass(props.Tone)), fmt.Sprintf("%d%%", props.Percent)),
	)
	bar := uiw.ProgressBar(uiw.ProgressBarProps{Percent: props.Percent, Tone: props.Bar, Class: "mt-1.5"})

	// Every row drills to its own budget card (flashed) on /budgets — the
	// over-state keeps its stronger chrome, but a healthy budget is just as
	// inspectable (parity scan: visualizations route to their source).
	cls := "dash-drill"
	if props.Over {
		cls = "budget-over-row"
	}
	return Button(css.Class(cls, tw.WFull, tw.TextLeft),
		Type("button"),
		Attr("aria-label", uistate.T("dashboard.budgetDrillTitle")),
		Attr("title", uistate.T("dashboard.budgetDrillTitle")),
		OnClick(openBudgets),
		header, bar,
	)
}

// anomalyHubRowProps carries one SMART anomaly finding to its per-row component.
type anomalyHubRowProps struct {
	Insight smart.Insight
	Route   string
	OnClick func()
}

// anomalyHubRow renders one flagged-activity row on the dashboard anomaly-hub
// widget. It is its own component so OnClick registers at a stable hook position
// across the list (no On* in loops). Reuses the same visual treatment as
// SmartAnomalyInsightRow on /insights.
func anomalyHubRow(p anomalyHubRowProps) ui.Node {
	navigate := ui.UseEvent(func() { p.OnClick() })
	iconName := icon.AlertTriangle
	if p.Insight.Severity == smart.SeverityInfo {
		iconName = icon.AlertCircle
	}
	return Button(
		css.Class("insight-row insight-row-action"),
		Type("button"),
		Attr("aria-label", p.Insight.Title),
		OnClick(navigate),
		Span(ClassStr("insight-dot text-down"), uiw.Icon(iconName, css.Class(tw.W4, tw.H4))),
		// WFull + default stretch (no ItemsStart) so the Truncate/LineClamp
		// children fill the row and don't overflow the card.
		Div(css.Class(tw.Flex, tw.FlexCol, tw.MinW0, tw.WFull),
			Span(css.Class(tw.FontMD, tw.FontMedium, tw.Truncate), p.Insight.Title),
			Span(css.Class("muted", tw.FontSM, tw.LineClamp2), p.Insight.Detail),
		),
	)
}

// anomalyHubViewAllProps carries the navigation callback to the drill-through button.
type anomalyHubViewAllProps struct {
	OnClick func()
}

// anomalyHubViewAll is the "View full analysis" link at the bottom of the widget.
// Its own component keeps the navigate hook at a stable position outside any loop.
func anomalyHubViewAll(p anomalyHubViewAllProps) ui.Node {
	open := ui.UseEvent(func() { p.OnClick() })
	return Button(
		css.Class("btn-link t-caption", tw.Mt2, tw.SelfStart),
		Type("button"),
		Attr("aria-label", uistate.T("dashboard.anomalyHubViewAllAria")),
		OnClick(open),
		uistate.T("dashboard.anomalyHubViewAll"),
	)
}

// anomalyHubWidget is the R25 "Flagged activity" dashboard tile. It runs the four
// anomaly-type SMART detectors (SMART-A1 balance, SMART-T2 duplicates, SMART-T6
// spending spikes, SMART-T7 missing transaction) unconditionally — no Smart opt-in
// gate — and surfaces the top 1–3 findings as a compact bento widget. Drill-through
// navigates to /insights for the full analysis. Returns a full bento tile.
func anomalyHubWidget(app *appstate.App) ui.Node {
	nav := router.UseNavigate()

	const widgetID = "anomaly-hub"
	const maxRows = 3

	pr := uistate.UsePrefs().Get()
	flagged := runAnomalyDetectors(app, pr.WeekStartWeekday())

	// Cap at maxRows so the widget stays glanceable.
	if len(flagged) > maxRows {
		flagged = flagged[:maxRows]
	}

	toInsights := func() { nav.Navigate(uistate.RoutePath("/insights")) }

	var body ui.Node
	if len(flagged) == 0 {
		body = Div(
			P(css.Class("t-body", tw.TextUp), uistate.T("dashboard.anomalyHubClear")),
			ui.CreateElement(anomalyHubViewAll, anomalyHubViewAllProps{OnClick: toInsights}),
		)
	} else {
		rows := make([]ui.Node, 0, len(flagged))
		for _, ins := range flagged {
			route := "/transactions"
			if ins.Page == smart.PageAccounts {
				route = "/accounts"
			}
			capturedIns := ins
			capturedRoute := route
			rows = append(rows, ui.CreateElement(anomalyHubRow, anomalyHubRowProps{
				Insight: capturedIns,
				Route:   capturedRoute,
				OnClick: func() { nav.Navigate(uistate.RoutePath(capturedRoute)) },
			}))
		}
		body = Div(
			P(css.Class("t-caption", tw.TextDim, tw.Mb2), uistate.T("dashboard.anomalyHubHint")),
			Div(css.Class("insight-list"), rows),
			ui.CreateElement(anomalyHubViewAll, anomalyHubViewAllProps{OnClick: toInsights}),
		)
	}

	return uiw.Widget(uiw.WidgetProps{
		ID: widgetID, Title: uistate.T("dashboard.anomalyHubTitle"), Draggable: true, Resizable: true,
		GridColumn: "1 / span 2", GridRow: "11",
		Body: body,
	})
}
