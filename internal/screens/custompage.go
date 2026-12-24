// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountpicker"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/chartspec"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/pages"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
	"github.com/monstercameron/CashFlux/internal/widgetdata"
	"github.com/monstercameron/CashFlux/internal/widgetengine"
	"github.com/monstercameron/CashFlux/internal/widgetregistry"
	"github.com/monstercameron/CashFlux/internal/widgetsource"
	"github.com/monstercameron/CashFlux/internal/widgetspec"
	"github.com/monstercameron/GoWebComponents/v8/css"
	_ "github.com/monstercameron/GoWebComponents/v8/html/markdown"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// pageCtx is the precomputed data every widget on a page draws from: the engine
// variable surface plus the raw entity slices and currency context. Built once
// per render and passed to each tile, so widgets stay cheap and consistent.
type pageCtx struct {
	Vars        map[string]float64
	App         *appstate.App
	Rates       currency.Rates
	Base        string
	Start, End  time.Time
	PeriodLabel string
}

// CustomPage renders a user-authored page resolved by its slug: a toolbar to add
// widgets, then the page's bento grid of custom widgets bound to the app engine.
// A slug with no matching page shows a friendly not-found message.
func CustomPage(slug string) ui.Node {
	app := appstate.Default
	if app == nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.T("common.notReady"))})
	}
	page, ok := pages.BySlug(app.CustomPages(), slug)
	if !ok {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.T("pages.notFound"))})
	}

	// A version counter forces a re-render after a mutation (add/delete/resize/
	// reorder widget) that doesn't change the route.
	version := ui.UseState(0)
	_ = version.Get()
	refresh := func() { version.Set(version.Get() + 1) }

	// dragSrc holds the id of the widget being dragged, so a drop on another tile
	// can reorder the page's layout. Held here so it survives across the tiles.
	dragSrc := ui.UseState("")

	// Above the fold on mount: the first couple of widgets. The rest of the grid
	// (each an isolated tile that hydrates its own data/chart) mounts ~300ms after
	// first paint, so a widget-heavy custom page paints immediately.
	pageReady := useAfterSettle("custompage:" + slug)

	// reorderWidget moves the dragged widget in front of the drop target in the
	// page's layout, then persists. resizeWidget cycles a widget's width/height.
	reorderWidget := func(targetID string) {
		src := dragSrc.Get()
		dragSrc.Set("")
		if src == "" || src == targetID {
			return
		}
		pg, ok := pages.ByID(app.CustomPages(), page.ID)
		if !ok {
			return
		}
		pg.Layout = ensureLayout(pg)
		pg.Layout = dashlayout.Move(pg.Layout, src, layoutIndex(pg.Layout, targetID))
		_ = app.PutCustomPage(pg)
		refresh()
	}
	resizeWidget := func(id string, widthAxis bool) {
		pg, ok := pages.ByID(app.CustomPages(), page.ID)
		if !ok {
			return
		}
		pg.Layout = ensureLayout(pg)
		for _, it := range pg.Layout {
			if it.ID != id {
				continue
			}
			col, row := it.ColSpan, it.RowSpan
			if widthAxis {
				col = dashlayout.CycleSpan(col, 4, false)
			} else {
				row = dashlayout.CycleSpan(row, 3, false)
			}
			pg.Layout = dashlayout.ResizeItem(pg.Layout, id, col, row)
			break
		}
		_ = app.PutCustomPage(pg)
		refresh()
	}

	base := app.Settings().BaseCurrency
	if base == "" {
		base = "USD"
	}
	rates := app.Settings().RatesIn(base)
	// The FULL memoized engine surface — the same one the dashboard, Studio, and
	// formula builder evaluate against. A partial hand-rolled Data here used to
	// silently fall back to the default molecules (ignoring Studio overrides) and
	// miss the cf_*/pool_*/recurring_* var families, so a KPI tile could disagree
	// with a chart of the same figure on the same page — while also recomputing
	// the whole surface on every re-render.
	periodW := uistate.UsePeriod().Get()
	pStart, pEnd := periodW.Range()
	ctx := pageCtx{
		Vars:        liveEngineVars(app),
		App:         app,
		Rates:       rates,
		Base:        base,
		Start:       pStart,
		End:         pEnd,
		PeriodLabel: periodW.Label(),
	}

	toolbar := ui.CreateElement(addWidgetBar, addWidgetBarProps{PageID: page.ID, Refresh: refresh})

	if len(page.Widgets) == 0 {
		return Div(
			toolbar,
			uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.T("pages.empty"))}),
		)
	}

	// Place widgets on the 4-column grid from the page's saved layout (falling back
	// to a default size for any widget missing a layout entry).
	items := page.Layout
	if len(items) == 0 {
		for _, w := range page.Widgets {
			items = append(items, dashlayout.Item{ID: w.ID, ColSpan: 1, RowSpan: 1})
		}
	}
	layout := dashlayout.Pack(items, 4)

	tiles := make([]ui.Node, 0, len(page.Widgets))
	for _, w := range page.Widgets {
		w := w
		p, has := layout.Get(w.ID)
		col, row := "auto", "auto"
		colSpan, rowSpan := 1, 1
		if has {
			col, row = p.GridColumn(), p.GridRow()
			colSpan, rowSpan = p.ColSpan, p.RowSpan
		}
		id := w.ID
		tiles = append(tiles, ui.CreateElement(customTile, customTileProps{
			PageID: page.ID, Widget: w, Ctx: ctx, GridColumn: col, GridRow: row, ColSpan: colSpan, RowSpan: rowSpan, Refresh: refresh,
			OnDragStart: func() { dragSrc.Set(id) },
			OnDrop:      func() { reorderWidget(id) },
			OnResizeW:   func() { resizeWidget(id, true) },
			OnResizeH:   func() { resizeWidget(id, false) },
		}))
	}

	visible := tiles
	if !pageReady && len(tiles) > 2 {
		visible = tiles[:2] // above-the-fold widgets first; the rest hydrate after paint
	}
	return Div(
		toolbar,
		Div(css.Class("bento"), visible),
	)
}

type customTileProps struct {
	PageID      string
	Widget      domain.PageWidget
	Ctx         pageCtx
	GridColumn  string
	GridRow     string
	ColSpan     int
	RowSpan     int
	Refresh     func()
	OnDragStart func()
	OnDrop      func()
	OnResizeW   func()
	OnResizeH   func()
}

// customTile renders one widget instance as a bento cell. Its header is a drag
// handle (drop onto another tile to reorder), with width/height resize buttons, an
// edit toggle, and a delete button; the body is the type's renderer, or an inline
// edit form while editing. It's its own component so its hooks (edit state, click
// handlers) stay stable across the widget list.
func customTile(props customTileProps) ui.Node {
	w := props.Widget
	pageID := props.PageID
	editing := ui.UseState(false)

	del := func() {
		app := appstate.Default
		if app == nil {
			return
		}
		page, ok := pages.ByID(app.CustomPages(), pageID)
		if !ok {
			return
		}
		page.Widgets = removeWidget(page.Widgets, w.ID)
		page.Layout = removeLayoutItem(page.Layout, w.ID)
		_ = app.PutCustomPage(page)
		if props.Refresh != nil {
			props.Refresh()
		}
	}

	title := w.Title
	if title == "" {
		if w.Type == widgetTypeComponent {
			if d, ok := widgetregistry.Get(w.Binding.Source); ok {
				title = uistate.T(d.NameKey)
			}
		}
		if title == "" {
			title = widgetTypeLabel(w.Type)
		}
	}

	// Drill-down route to the backing page that owns this tile's data.
	var route string
	switch w.Type {
	case widgetTypeComponent:
		route = componentRoute(w.Binding.Source)
	case widgetspec.TypeList:
		route = widgetdata.SourceRoute(w.Binding.Source)
	case widgetspec.TypeChart:
		route = "/accounts"
	}
	var titleNode ui.Node = Text(title)
	if route != "" {
		titleNode = A(css.Class("cp-title-link"), Attr("href", uistate.RoutePath(route)), title)
	}
	var scopePill ui.Node = Fragment()
	if aid := w.Config[widgetdata.AccountScopeKey]; aid != "" && props.Ctx.App != nil {
		for _, a := range props.Ctx.App.Accounts() {
			if a.ID == aid {
				scopePill = Span(css.Class("cp-scope-pill"), a.Name)
				break
			}
		}
	}

	// The header doubles as the drag handle for reordering. The tile actions
	// (resize / edit / delete) live in the app-standard ⋯ menu — the old strip
	// of always-visible glyph buttons (↔ ↕ ✎ ✕) read as dated chrome.
	header := Div(css.Class("wh"),
		Attr("draggable", "true"),
		OnDragStart(func() {
			if props.OnDragStart != nil {
				props.OnDragStart()
			}
		}),
		OnDragOver(Prevent(func() {})),
		OnDrop(Prevent(func() {
			if props.OnDrop != nil {
				props.OnDrop()
			}
		})),
		Span(css.Class("grip", tw.CursorGrab), Attr("aria-label", uistate.T("custompage.dragReorder")), Attr("role", "button"), uiw.Icon(icon.MoreH, css.Class(tw.W4, tw.H4))),
		H2(titleNode, scopePill),
		uiw.KebabMenu(uiw.KebabMenuProps{
			ID:           "cpw-menu-" + w.ID,
			ToggleTestID: "cpw-menu-btn-" + w.ID,
			ToggleClass:  "gear-inline",
			Items: []ui.Node{
				Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"),
					Title(uistate.T("pages.resizeWidth")), OnClick(func() {
						if props.OnResizeW != nil {
							props.OnResizeW()
						}
					}), uistate.T("pages.resizeWidth")),
				Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"),
					Title(uistate.T("pages.resizeHeight")), OnClick(func() {
						if props.OnResizeH != nil {
							props.OnResizeH()
						}
					}), uistate.T("pages.resizeHeight")),
				Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"),
					Attr("data-testid", "cpw-edit-"+w.ID),
					Title(uistate.T("pages.editWidget")), OnClick(func() { editing.Set(!editing.Get()) }), uistate.T("pages.editWidget")),
				Button(css.Class("add-item danger"), Type("button"), Attr("role", "menuitem"),
					Attr("data-testid", "cpw-delete-"+w.ID),
					Title(uistate.T("pages.deleteWidget")), OnClick(del), uistate.T("pages.deleteWidget")),
			},
		}),
	)

	var body ui.Node
	if editing.Get() {
		body = ui.CreateElement(editWidgetForm, editWidgetFormProps{
			PageID: pageID, Widget: w, Ctx: props.Ctx,
			OnDone: func() {
				editing.Set(false)
				if props.Refresh != nil {
					props.Refresh()
				}
			},
		})
	} else if w.Type == widgetTypeComponent {
		body = renderLiveComponent(w, props.Ctx, props.ColSpan, props.RowSpan)
	} else {
		body = widgetBody(w, props.Ctx)
	}

	return Div(css.Class("w"),
		Attr("style", "grid-column:"+props.GridColumn+";grid-row:"+props.GridRow),
		header,
		Div(css.Class("wbody"), body),
	)
}

// layoutIndex returns the position of id in items, or 0 if absent (so a drop falls
// to the front rather than erroring).
func layoutIndex(items []dashlayout.Item, id string) int {
	for i, it := range items {
		if it.ID == id {
			return i
		}
	}
	return 0
}

// ensureLayout returns the page's layout, synthesizing a default 1×1 entry for any
// widget missing one (older pages or after an add), so reorder/resize always have
// a layout to operate on.
func ensureLayout(p domain.CustomPage) []dashlayout.Item {
	have := map[string]bool{}
	out := append([]dashlayout.Item(nil), p.Layout...)
	for _, it := range out {
		have[it.ID] = true
	}
	for _, w := range p.Widgets {
		if !have[w.ID] {
			out = append(out, dashlayout.Item{ID: w.ID, ColSpan: 1, RowSpan: 1})
		}
	}
	return out
}

type editWidgetFormProps struct {
	PageID string
	Widget domain.PageWidget
	Ctx    pageCtx
	OnDone func()
}

// editWidgetForm is the inline editor shown in a tile while editing: it edits the
// widget's title and its one binding (KPI formula + format, list source, text,
// or artifact), then saves the change back into the page. Its own component so its
// field hooks are stable; all hooks run unconditionally (the per-type control just
// picks which states to show).
func editWidgetForm(props editWidgetFormProps) ui.Node {
	w := props.Widget
	title := ui.UseState(w.Title)
	expr := ui.UseState(w.Binding.Expr)
	format := ui.UseState(w.Config["format"])
	source := ui.UseState(w.Binding.Source)
	text := ui.UseState(w.Config["text"])
	artifact := ui.UseState(w.Binding.ArtifactID)
	acctScope := ui.UseState(w.Config[widgetdata.AccountScopeKey])
	periodOvr := ui.UseState(w.Config[widgetdata.PeriodOverrideKey])
	schemaCfg := ui.UseState(cloneWidgetCfg(w.Config))

	onTitle := ui.UseEvent(func(v string) { title.Set(v) })
	onExpr := ui.UseEvent(func(v string) { expr.Set(v) })
	onText := ui.UseEvent(func(v string) { text.Set(v) })
	onFormat := ui.UseEvent(func(e ui.Event) { format.Set(e.GetValue()) })
	onSource := ui.UseEvent(func(e ui.Event) { source.Set(e.GetValue()) })
	onArtifact := ui.UseEvent(func(e ui.Event) { artifact.Set(e.GetValue()) })
	onAcctScope := func(id string) { acctScope.Set(id) }
	onPeriodOvr := ui.UseEvent(func(e ui.Event) { periodOvr.Set(e.GetValue()) })
	setSchemaKey := func(k, v string) {
		next := cloneWidgetCfg(schemaCfg.Get())
		next[k] = v
		schemaCfg.Set(next)
	}

	// The form mounts only while editing, so focus the title field on mount so the
	// cursor lands there without a click (§6.7). The stable dep runs it just once.
	ui.UseEffect(func() func() {
		focusByID("widget-edit-" + w.ID)
		return nil
	}, w.ID)

	save := func() {
		app := appstate.Default
		if app == nil {
			return
		}
		pg, ok := pages.ByID(app.CustomPages(), props.PageID)
		if !ok {
			return
		}
		for i := range pg.Widgets {
			if pg.Widgets[i].ID != w.ID {
				continue
			}
			nw := pg.Widgets[i]
			nw.Title = title.Get()
			if nw.Config == nil {
				nw.Config = map[string]string{}
			}
			switch nw.Type {
			case widgetTypeComponent:
				nw.Config = cloneWidgetCfg(schemaCfg.Get())
				nw.Config[widgetdata.AccountScopeKey] = acctScope.Get()
				nw.Config[widgetdata.PeriodOverrideKey] = periodOvr.Get()
			case widgetspec.TypeKPI:
				nw.Binding.Expr = expr.Get()
				nw.Config["format"] = format.Get()
			case widgetspec.TypeList:
				nw.Binding.Source = source.Get()
				nw.Config[widgetdata.AccountScopeKey] = acctScope.Get()
			case widgetspec.TypeText:
				nw.Config["text"] = text.Get()
			case widgetspec.TypeImage, widgetspec.TypeTable:
				nw.Binding.ArtifactID = artifact.Get()
			}
			pg.Widgets[i] = nw
			break
		}
		_ = app.PutCustomPage(pg)
		if props.OnDone != nil {
			props.OnDone()
		}
	}

	// The binding control depends on the widget type.
	var bindCtl ui.Node
	switch w.Type {
	case widgetTypeComponent:
		fields := []ui.Node{
			cpAccountScopeSelect(props.Ctx.App, "cp-edit-scope-account", acctScope.Get(), onAcctScope),
			cpPeriodOverrideSelect(periodOvr.Get(), onPeriodOvr),
		}
		if sch, ok := widgetcfg.SchemaFor(w.Binding.Source); ok {
			cur := schemaCfg.Get()
			for _, f := range sch.Fields {
				f := f
				fields = append(fields, ui.CreateElement(cpSchemaFieldRow, cpSchemaFieldProps{
					Field:    f,
					Value:    f.Str(cur),
					OnChange: func(v string) { setSchemaKey(f.Key, v) },
				}))
			}
		}
		bindCtl = Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap15), fields)
	case widgetspec.TypeKPI:
		bindCtl = Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap1),
			Input(css.Class("field"), Attr("placeholder", uistate.T("pages.kpiFormula")), OnInput(onExpr), uiw.FieldValue(expr.Get())),
			Select(css.Class("field"), OnChange(onFormat),
				Option(Value("number"), SelectedIf(format.Get() == "number"), "number"),
				Option(Value("percent"), SelectedIf(format.Get() == "percent"), "percent"),
				Option(Value("currency"), SelectedIf(format.Get() == "currency"), "currency"),
			),
		)
	case widgetspec.TypeList:
		opts := make([]ui.Node, 0)
		for _, d := range widgetspec.ListSources() {
			opts = append(opts, Option(Value(d.Type), SelectedIf(source.Get() == d.Type), d.Label))
		}
		bindCtl = Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap15),
			Select(css.Class("field"), OnChange(onSource), opts),
			cpAccountScopeSelect(props.Ctx.App, "cp-edit-scope-account", acctScope.Get(), onAcctScope),
		)
	case widgetspec.TypeText:
		bindCtl = Input(css.Class("field"), Attr("placeholder", uistate.T("pages.textContent")), OnInput(onText), uiw.FieldValue(text.Get()))
	case widgetspec.TypeImage, widgetspec.TypeTable:
		opts := []ui.Node{Option(Value(""), uistate.T("pages.chooseArtifact"))}
		if appstate.Default != nil {
			for _, a := range appstate.Default.Artifacts() {
				if w.Type == widgetspec.TypeImage && a.Kind != artifacts.KindImage {
					continue
				}
				if w.Type == widgetspec.TypeTable && a.Kind == artifacts.KindImage {
					continue
				}
				opts = append(opts, Option(Value(a.ID), SelectedIf(artifact.Get() == a.ID), a.Name))
			}
		}
		bindCtl = Select(css.Class("field"), OnChange(onArtifact), opts)
	default:
		bindCtl = P(css.Class("muted"), uistate.T("pages.chartDefault"))
	}

	return Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap2),
		Input(css.Class("field"), Attr("id", "widget-edit-"+w.ID), Attr("placeholder", uistate.T("pages.widgetTitle")), OnInput(onTitle), uiw.FieldValue(title.Get())),
		bindCtl,
		Div(css.Class(tw.Flex, tw.Gap2),
			Button(css.Class("btn btn-primary"), Type("button"), OnClick(save), uistate.T("action.save")),
			Button(css.Class("btn"), Type("button"), OnClick(func() {
				if props.OnDone != nil {
					props.OnDone()
				}
			}), uistate.T("action.cancel")),
		),
	)
}

// widgetBody dispatches to the renderer for a widget's type. A widget carrying
// a unified-engine Spec renders through the engine instead of the legacy
// Binding — the same WidgetSpec shape the widget designer publishes.
func widgetBody(w domain.PageWidget, ctx pageCtx) ui.Node {
	if w.Spec != nil {
		return cpSpecBody(*w.Spec, ctx)
	}
	switch w.Type {
	case widgetspec.TypeKPI:
		return cpKPIBody(w, ctx)
	case widgetspec.TypeList:
		return listBody(w, ctx)
	case widgetspec.TypeChart:
		return chartBody(ctx)
	case widgetspec.TypeText:
		return textBody(w)
	case widgetspec.TypeImage:
		return cpImageBody(w, ctx)
	case widgetspec.TypeTable:
		return cpTableBody(w, ctx)
	default:
		return P(css.Class("empty"), uistate.T("pages.unknownWidget"))
	}
}

// cpSpecBody renders a unified-engine WidgetSpec's BODY inside a custom-page
// tile — the page keeps its own chrome (drag/resize/edit/delete); only the body
// is delegated. Scalar KPIs hydrate through widgetengine and paint the standard
// figure body; List/Table/Chart pipelines hydrate to a Frame and paint through
// the same generic frame bodies the dashboard's Studio-designed widgets use.
// Errors and panics degrade to an inline note so one bad spec can't take down
// the page.
func cpSpecBody(spec domain.WidgetSpec, ctx pageCtx) (node ui.Node) {
	defer func() {
		if rec := recover(); rec != nil {
			slog.Error("custom page spec widget panicked", "id", spec.ID, "recover", rec)
			node = P(css.Class("empty", tw.TextDim), uistate.T("dashboard.widgetLoadFailed"))
		}
	}()
	switch spec.Kind {
	case domain.KindKPI:
		view, err := widgetengine.HydrateKPI(spec.Scalar, widgetengine.Scope{Vars: ctx.Vars, Base: ctx.Base, TwoDecimals: ctx.Rates.TwoDecimals})
		if err != nil {
			slog.Warn("custom page: hydrate kpi failed", "id", spec.ID, "err", err)
			return kpiBody("—", "", "", "text-dim")
		}
		tone := ""
		if view.Value < 0 {
			tone = "text-down"
		}
		return kpiBody(view.Text, tone, view.Sub, "text-dim")
	case domain.KindList, domain.KindTable, domain.KindChart:
		fr, err := widgetengine.HydrateFrame(spec.Pipeline, cpDataCtx(ctx))
		if err != nil {
			slog.Warn("custom page: hydrate frame failed", "id", spec.ID, "err", err)
			return P(css.Class("empty", tw.TextDim), uistate.T("dashboard.widgetLoadFailed"))
		}
		if spec.Kind == domain.KindChart {
			return genericChartBody(fr, ctx.Base)
		}
		return genericListBody(fr, ctx.Base)
	}
	return P(css.Class("empty"), uistate.T("pages.unknownWidget"))
}

// cpDataCtx builds the engine DataCtx for a page spec's pipeline: unscoped
// household data over the current calendar month (custom pages carry no
// member-scope or period controls of their own).
func cpDataCtx(ctx pageCtx) widgetengine.DataCtx {
	now := time.Now()
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	app := ctx.App
	return widgetengine.DataCtx{
		Ledger: budgetLedgerForTransactions(app, app.Transactions()),
		Vars:   ctx.Vars, Base: ctx.Base,
		Accounts: app.Accounts(), Transactions: app.Transactions(),
		Budgets: app.Budgets(), Categories: app.Categories(), Recurring: app.Recurring(),
		Rates: ctx.Rates, Start: start, End: start.AddDate(0, 1, 0), Now: now,
		// The per-month variable surface behind "formula" series charts: the
		// same engineenv inputs the page's KPIs use, re-windowed per month and
		// memoized per (revision, window) — custom pages are unscoped, so the
		// store revision alone identifies the data.
		MonthVars: func(s, e time.Time) map[string]float64 {
			return memoMonthVars(revKey(app)+"|custompage", s, e, func() map[string]float64 {
				data := app.EngineRecords()
				data.Ledger, data.Rates, data.Now = budgetLedgerForTransactions(ctx.App, data.Transactions), ctx.Rates, monthEndNow(now, e)
				data.PeriodStart, data.PeriodEnd = s, e
				return engineenv.Vars(data)
			})
		},
	}
}

// cpImageBody renders an image artifact bound by ID.
func cpImageBody(w domain.PageWidget, ctx pageCtx) ui.Node {
	art, ok := findArtifact(ctx.App.Artifacts(), w.Binding.ArtifactID)
	if !ok || art.Kind != artifacts.KindImage {
		return P(css.Class("empty"), uistate.T("pages.pickArtifact"))
	}
	return ui.CreateElement(cpImageArtifact, cpImageArtifactProps{App: ctx.App, Artifact: art})
}

type cpImageArtifactProps struct {
	App      *appstate.App
	Artifact domain.Artifact
}

func cpImageArtifact(props cpImageArtifactProps) ui.Node {
	url := useArtifactImageURL(props.App, props.Artifact)
	if url == "" {
		return P(css.Class("empty"), uistate.T("pages.pickArtifact"))
	}
	return Img(Attr("src", url), Attr("alt", props.Artifact.Name),
		css.Class(tw.MaxWFull, tw.MaxHFull, tw.ObjectContain, tw.MAuto))
}

// cpTableBody renders a dataset artifact (columns + first rows) bound by ID.
func cpTableBody(w domain.PageWidget, ctx pageCtx) ui.Node {
	art, ok := findArtifact(ctx.App.Artifacts(), w.Binding.ArtifactID)
	if !ok || len(art.Columns) == 0 {
		return P(css.Class("empty"), uistate.T("pages.pickArtifact"))
	}
	head := make([]ui.Node, 0, len(art.Columns))
	for _, c := range art.Columns {
		head = append(head, Th(css.Class(tw.TextLeft, tw.Pr3, tw.TextFaint, tw.FontMedium), c))
	}
	bodyRows := make([]ui.Node, 0)
	for i, r := range art.Rows {
		if i >= 8 { // keep tiles compact; the artifact keeps the full data
			break
		}
		cells := make([]ui.Node, 0, len(r))
		for _, cell := range r {
			cells = append(cells, Td(css.Class(tw.Pr3, tw.Py05, tw.Truncate), cell))
		}
		bodyRows = append(bodyRows, Tr(cells))
	}
	return Table(css.Class("fig", tw.WFull, tw.FontXS),
		Thead(Tr(head)),
		Tbody(bodyRows),
	)
}

func findArtifact(arts []domain.Artifact, id string) (domain.Artifact, bool) {
	for _, a := range arts {
		if a.ID == id {
			return a, true
		}
	}
	return domain.Artifact{}, false
}

// cpKPIBody evaluates the widget's formula over the engine variables and shows the
// result, formatted per the widget's "format" config (number/percent/currency).
func cpKPIBody(w domain.PageWidget, ctx pageCtx) ui.Node {
	val, err := widgetspec.EvalKPI(w.Binding.Expr, ctx.Vars)
	if err != nil {
		// Show a friendly muted placeholder rather than the raw error string, so a
		// KPI added without a formula doesn't alarm the user with developer text.
		return P(css.Class("empty"), uistate.T("pages.kpiNoFormula"))
	}
	return Div(css.Class(tw.Flex, tw.FlexCol, tw.JustifyCenter, tw.HFull),
		Div(css.Class("fig", tw.FontDisplay, tw.Font2XL), widgetdata.KPIText(val, w.Config["format"], ctx.Base, ctx.Rates.TwoDecimals)),
	)
}

// listBody shows up to N rows from the widget's data source. The row data
// (source selection, newest-first ordering, formatting, cap) is computed by the
// pure internal/widgetdata package; this just renders the rows.
func listBody(w domain.PageWidget, ctx pageCtx) ui.Node {
	accts, txns := widgetdata.ResolveAccountScope(ctx.App.Accounts(), ctx.App.Transactions(), w.Config[widgetdata.AccountScopeKey])
	if strings.TrimSpace(w.Config[widgetdata.AccountScopeKey]) != "" && len(accts) == 0 {
		return P(css.Class("empty"), uistate.T("pages.accountDeleted"))
	}
	data := widgetdata.Data{
		Transactions: txns, Accounts: accts,
		Budgets: ctx.App.Budgets(), Goals: ctx.App.Goals(), Tasks: ctx.App.Tasks(),
		Recurring: ctx.App.Recurring(), Rates: ctx.Rates, Now: time.Now(),
	}
	// Apply the binding's tag filter — the one filter form the page widgets
	// use ("tag:business" keeps only transactions carrying that tag). It was
	// silently ignored, so the "Side projects & business" list showed the same
	// generic feed as the dashboard.
	if w.Binding.Source == "transactions" {
		if tag, ok := strings.CutPrefix(strings.TrimSpace(w.Binding.Filter), "tag:"); ok && strings.TrimSpace(tag) != "" {
			tag = strings.TrimSpace(tag)
			filtered := make([]domain.Transaction, 0, len(data.Transactions))
			for _, t := range data.Transactions {
				for _, tg := range t.Tags {
					if strings.EqualFold(tg, tag) {
						filtered = append(filtered, t)
						break
					}
				}
			}
			data.Transactions = filtered
		}
	}
	rows, ok := widgetdata.ListRows(w.Binding.Source, data, widgetdata.DefaultListRows)
	if !ok {
		return P(css.Class("empty"), uistate.T("pages.pickSource"))
	}
	if len(rows) == 0 {
		return P(css.Class("empty"), uistate.T("pages.noData"))
	}
	nodes := make([]ui.Node, 0, len(rows))
	for _, r := range rows {
		// A muted sub-line (e.g. the transaction date) distinguishes rows that
		// share a label — otherwise five "Side-project revenue" rows read as dupes.
		label := ui.Node(Span(css.Class("row-desc", tw.Truncate), r.Label))
		if r.Sub != "" {
			label = Div(css.Class(tw.Flex, tw.FlexCol, tw.MinW0),
				Span(css.Class("row-desc", tw.Truncate), r.Label),
				Span(css.Class("t-caption", tw.TextDim), r.Sub),
			)
		}
		nodes = append(nodes, Div(css.Class("row"),
			label,
			Span(css.Class("amount fig"), r.Value),
		))
	}
	return Div(css.Class("rows"), nodes)
}

// chartBody renders the net-worth trend over the last six months — a sensible
// default chart for a custom page. (A configurable series follows.)
func chartBody(ctx pageCtx) ui.Node {
	app := ctx.App
	accounts, txns := app.Accounts(), app.Transactions()
	net, _, _, _ := ledger.NetWorth(accounts, txns, ctx.Rates)
	cutoffs := widgetdata.ChartWindow(time.Now(), 6)
	fr := widgetsource.NetWorthSeries(accounts, txns, ctx.Rates, cutoffs)
	tCol, _ := fr.Column("t")
	vCol, _ := fr.Column("value")
	div := minorPerMajor(net.Currency)
	pts := make([]chartspec.Point, fr.Rows)
	for i := range fr.Rows {
		pts[i] = chartspec.Point{X: float64(i), Y: vCol.Num(i) / div, Label: time.Unix(int64(tCol.Num(i)), 0).UTC().Format("Jan '06")}
	}
	yFmt := ".3~s"
	if currency.Symbol(net.Currency) == "$" {
		yFmt = "$.3~s"
	}
	spec := chartspec.Spec{
		Kind:   chartspec.Area,
		Series: []chartspec.Series{{Name: uistate.T("nav.netWorth"), Points: pts}},
		Y:      chartspec.Axis{Format: yFmt},
	}
	chart := uiw.Chart(uiw.ChartProps{Spec: spec, Height: "140px", Label: uistate.T("dashboard.netWorthTrend")})
	if len(fr.Missing) == 0 {
		return chart
	}
	return Div(chart, missingRatesNote(fr.Missing))
}

// textBody renders the widget's authored text.
// textBody renders the text widget's content as Markdown (C66/C32) so a note
// can carry headings, lists, emphasis, and links — not just a flat paragraph.
// The framework's Markdown escapes raw HTML and drops active URL schemes, so
// even imported page content can't smuggle an executable href.
func textBody(w domain.PageWidget) ui.Node {
	t := w.Config["text"]
	if t == "" {
		return P(css.Class("empty"), uistate.T("pages.emptyText"))
	}
	return Div(css.Class("md md-widget muted"),
		Markdown(t, MarkdownRenderOptions{LinkTarget: "_blank", LinkRel: "noopener noreferrer"}))
}

// --- small helpers ---

func widgetTypeLabel(t string) string {
	for _, d := range widgetspec.Catalog() {
		if d.Type == t {
			return d.Label
		}
	}
	return t
}

func minorPerMajor(cur string) float64 {
	div := 1.0
	for i := 0; i < currency.Decimals(cur); i++ {
		div *= 10
	}
	return div
}

func removeWidget(ws []domain.PageWidget, id string) []domain.PageWidget {
	out := ws[:0:0]
	for _, w := range ws {
		if w.ID != id {
			out = append(out, w)
		}
	}
	return out
}

func removeLayoutItem(items []dashlayout.Item, id string) []dashlayout.Item {
	out := items[:0:0]
	for _, it := range items {
		if it.ID != id {
			out = append(out, it)
		}
	}
	return out
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func itoaPct(p int) string {
	return strconv.Itoa(p) + "%"
}

type addWidgetBarProps struct {
	PageID  string
	Refresh func()
}

// addWidgetBar is the page toolbar: an "Add widget" button that reveals a small
// form to pick a type, name it, and set its one binding (KPI formula, list
// source, or text), then appends the widget to the page. It's a single stable
// component instance so its form hooks don't run inside a loop.
func addWidgetBar(props addWidgetBarProps) ui.Node {
	open := ui.UseState(false)
	wtype := ui.UseState(widgetspec.TypeKPI)
	title := ui.UseState("")
	bind := ui.UseState("") // formula (KPI), source (List), component ID, or text (Text)
	acctScope := ui.UseState("")
	periodOvr := ui.UseState("")

	onType := ui.UseEvent(func(v string) { wtype.Set(v) })
	onTitle := ui.UseEvent(func(v string) { title.Set(v) })
	onBind := ui.UseEvent(func(v string) { bind.Set(v) })
	onAcctScope := func(id string) { acctScope.Set(id) }
	onPeriodOvr := ui.UseEvent(func(e ui.Event) { periodOvr.Set(e.GetValue()) })
	onOpen := ui.UseEvent(func() { open.Set(true) })

	addWidget := func() {
		app := appstate.Default
		if app == nil {
			return
		}
		page, ok := pages.ByID(app.CustomPages(), props.PageID)
		if !ok {
			return
		}
		w := domain.PageWidget{ID: id.New(), Type: wtype.Get(), Title: title.Get(), Config: map[string]string{}}
		span, rowSpan := 1, 1
		switch wtype.Get() {
		case widgetTypeComponent:
			catalog := liveComponentCatalog()
			chosenID := bind.Get()
			if chosenID == "" && len(catalog) > 0 {
				chosenID = catalog[0].ID
			}
			w.Binding.Source = chosenID
			if acctScope.Get() != "" {
				w.Config[widgetdata.AccountScopeKey] = acctScope.Get()
			}
			if periodOvr.Get() != "" {
				w.Config[widgetdata.PeriodOverrideKey] = periodOvr.Get()
			}
			for _, opt := range catalog {
				if opt.ID == chosenID {
					span, rowSpan = opt.ColSpan, opt.RowSpan
					break
				}
			}
		case widgetspec.TypeKPI:
			w.Binding.Expr = bind.Get()
			w.Config["format"] = "number"
		case widgetspec.TypeList:
			w.Binding.Source = firstNonEmpty(bind.Get(), widgetspec.SourceTransactions)
			if acctScope.Get() != "" {
				w.Config[widgetdata.AccountScopeKey] = acctScope.Get()
			}
			span = 2
		case widgetspec.TypeText:
			w.Config["text"] = bind.Get()
		case widgetspec.TypeImage, widgetspec.TypeTable:
			w.Binding.ArtifactID = bind.Get()
		case widgetspec.TypeChart:
			span = 2
		}
		page.Widgets = append(page.Widgets, w)
		page.Layout = append(page.Layout, dashlayout.Item{ID: w.ID, ColSpan: span, RowSpan: rowSpan})
		if err := app.PutCustomPage(page); err != nil {
			return
		}
		title.Set("")
		bind.Set("")
		acctScope.Set("")
		periodOvr.Set("")
		open.Set(false)
		if props.Refresh != nil {
			props.Refresh()
		}
	}

	if !open.Get() {
		return Div(css.Class(tw.Mb3),
			Button(css.Class("btn btn-primary"), Type("button"), Attr("data-testid", "cp-add-widget-btn"), OnClick(onOpen),
				uistate.T("pages.addWidget")),
		)
	}

	// Type selector — includes Live CashFlux components plus custom widget types.
	typeOpts := []ui.Node{
		Option(Value(widgetTypeComponent), SelectedIf(wtype.Get() == widgetTypeComponent), uistate.T("pages.liveWidget")),
	}
	for _, d := range widgetspec.Catalog() {
		typeOpts = append(typeOpts, Option(Value(d.Type), SelectedIf(wtype.Get() == d.Type), d.Label))
	}

	// The binding control depends on the chosen type.
	var bindControl ui.Node
	switch wtype.Get() {
	case widgetTypeComponent:
		catalog := liveComponentCatalog()
		compOpts := make([]ui.Node, 0, len(catalog))
		selectedComp := bind.Get()
		if selectedComp == "" && len(catalog) > 0 {
			selectedComp = catalog[0].ID
		}
		for _, opt := range catalog {
			compOpts = append(compOpts, Option(Value(opt.ID), SelectedIf(selectedComp == opt.ID), opt.Label))
		}
		bindControl = Fragment(
			Select(css.Class("field"), Attr("data-testid", "cp-add-component"), Attr("aria-label", uistate.T("pages.widget")), OnChange(onBind), compOpts),
			cpAccountScopeSelect(appstate.Default, "cp-add-scope-account", acctScope.Get(), onAcctScope),
			cpPeriodOverrideSelect(periodOvr.Get(), onPeriodOvr),
		)
	case widgetspec.TypeKPI:
		bindControl = Input(css.Class("field"), Attr("aria-label", uistate.T("pages.kpiFormula")),
			Attr("placeholder", uistate.T("pages.kpiFormula")), OnInput(onBind), uiw.FieldValue(bind.Get()))
	case widgetspec.TypeList:
		srcOpts := make([]ui.Node, 0)
		for _, d := range widgetspec.ListSources() {
			srcOpts = append(srcOpts, Option(Value(d.Type), SelectedIf(bind.Get() == d.Type), d.Label))
		}
		bindControl = Fragment(
			Select(css.Class("field"), Attr("aria-label", uistate.T("pages.pickSource")),
				OnChange(onBind), srcOpts),
			cpAccountScopeSelect(appstate.Default, "cp-add-scope-account", acctScope.Get(), onAcctScope),
		)
	case widgetspec.TypeText:
		bindControl = Input(css.Class("field"), Attr("aria-label", uistate.T("pages.textContent")),
			Attr("placeholder", uistate.T("pages.textContent")), OnInput(onBind), uiw.FieldValue(bind.Get()))
	case widgetspec.TypeImage, widgetspec.TypeTable:
		arts := appstate.Default.Artifacts()
		artOpts := []ui.Node{Option(Value(""), uistate.T("pages.chooseArtifact"))}
		for _, a := range arts {
			// Image widgets list image artifacts; Table widgets list datasets.
			if wtype.Get() == widgetspec.TypeImage && a.Kind != artifacts.KindImage {
				continue
			}
			if wtype.Get() == widgetspec.TypeTable && a.Kind == artifacts.KindImage {
				continue
			}
			artOpts = append(artOpts, Option(Value(a.ID), SelectedIf(bind.Get() == a.ID), a.Name))
		}
		bindControl = Select(css.Class("field"), Attr("aria-label", uistate.T("pages.chooseArtifact")),
			OnChange(onBind), artOpts)
	default: // Chart needs no binding in Phase B
		bindControl = P(css.Class("muted"), uistate.T("pages.chartDefault"))
	}

	return uiw.Card(uiw.CardProps{
		ClassParts: []any{tw.Mb3},
		Body: Fragment(
			Div(css.Class("form-grid"),
				Select(css.Class("field"), Attr("data-testid", "cp-add-type"), Attr("aria-label", uistate.T("pages.labelType")), OnChange(onType), typeOpts),
				Input(css.Class("field"), Attr("aria-label", uistate.T("pages.widgetTitle")), Attr("placeholder", uistate.T("pages.widgetTitle")), OnInput(onTitle), uiw.FieldValue(title.Get())),
				bindControl,
			),
			Div(css.Class(tw.Flex, tw.Gap2, tw.Mt2),
				Button(css.Class("btn btn-primary"), Type("button"), Attr("data-testid", "cp-add-submit"), OnClick(addWidget), uistate.T("action.add")),
				Button(css.Class("btn"), Type("button"), OnClick(func() { open.Set(false) }), uistate.T("action.cancel")),
			),
		),
	})
}

func cloneWidgetCfg(src widgetcfg.Config) widgetcfg.Config {
	out := make(widgetcfg.Config, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

// cpAccountScopeSelect picks the account a widget is scoped to, or all accounts.
// id names the picker; the widget editor and the add-widget bar can both be open.
func cpAccountScopeSelect(app *appstate.App, id, selected string, onChange func(id string)) ui.Node {
	var accounts []domain.Account
	if app != nil {
		accounts = app.Accounts()
	}
	return accountpicker.Picker(accountpicker.Props{
		ID:         id,
		Label:      uistate.T("pages.accountScope"),
		Accounts:   accounts,
		Selected:   selected,
		OnChange:   onChange,
		ClearLabel: uistate.T("pages.allAccounts"),
		TestID:     "cp-scope-account",
	})
}

func cpPeriodOverrideSelect(selected string, onChange ui.Handler) ui.Node {
	return uiw.SelectInput(uiw.SelectInputProps{
		TestID:    "cp-scope-period",
		AriaLabel: uistate.T("pages.period"),
		Selected:  selected,
		Options: []uiw.SelectOption{
			{Value: widgetdata.PeriodFollow, Label: uistate.T("pages.periodFollow")},
			{Value: widgetdata.PeriodThisMonth, Label: uistate.T("pages.periodThisMonth")},
			{Value: widgetdata.PeriodLastMonth, Label: uistate.T("pages.periodLastMonth")},
			{Value: widgetdata.PeriodThisYear, Label: uistate.T("pages.periodThisYear")},
		},
		OnChangeHandler: onChange,
	})
}

type cpSchemaFieldProps struct {
	Field    widgetcfg.Field
	Value    string
	OnChange func(string)
}

// cpSchemaFieldRow renders one widgetcfg.Field inside a Custom Page widget's
// edit form as its own component so event hooks stay at stable positions.
func cpSchemaFieldRow(p cpSchemaFieldProps) ui.Node {
	f := p.Field
	onInput := ui.UseEvent(func(v string) {
		if p.OnChange != nil {
			p.OnChange(v)
		}
	})
	onSelect := ui.UseEvent(func(e ui.Event) {
		if p.OnChange != nil {
			p.OnChange(e.GetValue())
		}
	})
	onToggle := ui.UseEvent(func() {
		if p.OnChange != nil {
			if p.Value == "true" {
				p.OnChange("false")
			} else {
				p.OnChange("true")
			}
		}
	})
	// Register On* prop hooks unconditionally before branching on field kind.
	selectChange := OnChange(onSelect)
	toggleChange := OnChange(onToggle)
	textInput := OnInput(onInput)

	switch f.Type {
	case widgetcfg.Select:
		opts := make([]ui.Node, 0, len(f.Options))
		for _, o := range f.Options {
			opts = append(opts, Option(Value(o.Value), SelectedIf(p.Value == o.Value), o.Label))
		}
		return Label(css.Class(tw.Flex, tw.FlexCol, tw.Gap1),
			Span(css.Class("t-caption", tw.TextDim), f.Label),
			Select(css.Class("field"), Attr("aria-label", f.Label), selectChange, opts),
		)
	case widgetcfg.Toggle:
		return Label(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2),
			Input(append([]any{css.Class("cf-check"), Type("checkbox"), Attr("aria-label", f.Label), toggleChange}, checkedAttr(p.Value == "true")...)...),
			Span(css.Class("t-caption"), f.Label),
		)
	case widgetcfg.Number:
		return Label(css.Class(tw.Flex, tw.FlexCol, tw.Gap1),
			Span(css.Class("t-caption", tw.TextDim), f.Label),
			Input(css.Class("field"), Type("number"), Attr("aria-label", f.Label), textInput, uiw.FieldValue(p.Value)),
		)
	default:
		return Label(css.Class(tw.Flex, tw.FlexCol, tw.Gap1),
			Span(css.Class("t-caption", tw.TextDim), f.Label),
			Input(css.Class("field"), Attr("aria-label", f.Label), textInput, uiw.FieldValue(p.Value)),
		)
	}
}
