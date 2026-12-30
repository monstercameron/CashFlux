// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

func TestShowpieceReadoutFixedPositionAndReserve(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return Showpiece(ctx, ShowpieceOpts{
			ID: "plan", Title: kit.Lit("Plan"),
			Picture: PathPicture(rx.Const([]PathStop{
				{ID: "a", Name: "Short", State: StopOpen},
				{ID: "b", Name: "Pay off expensive debt", Note: "Question 1 of 3. Two cards left.", State: StopOpen},
			}), rx.Const("a")),
		})
	})
	page := testkit.RenderSSR(t, app.New(mux, app.WithI18n(i18n.Config{DefaultLocale: "en", Supported: []string{"en"}, Bundle: Bundle()})), "/t")
	rendered := strings.ReplaceAll(page.CSS, " ", "")
	for _, want := range []string{
		"flex:10100%",
		"@container(min-width:40rem)",
		"flex-wrap:nowrap",
		"visibility:hidden;pointer-events:none;user-select:none",
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("showpiece CSS missing %s in:\n%s", want, rendered)
		}
	}
	if !strings.Contains(page.HTML, `data-reads-reserve`) {
		t.Fatalf("missing hidden readout reserve element in:\n%s", page.HTML)
	}
	if !strings.Contains(page.HTML, "Pay off expensive debt") {
		t.Errorf("readout reserve should include longest step name in:\n%s", page.HTML)
	}
}

func TestShowpieceUnderLinkStaysMountedAndStickyOnPointerLeave(t *testing.T) {
	var opened []string
	dom := testkit.Mount(t, func(ctx context.Context) h.Node {
		ctx = i18n.WithBundle(ctx, Bundle())
		ctx = Provide(ctx, &Runtime{Commits: rx.New(uint64(0))})
		return Showpiece(ctx, ShowpieceOpts{
			ID: "path", Title: kit.Lit("Plan"),
			Picture: PathPicture(rx.Const([]PathStop{
				{ID: "now", Name: "Current step", State: StopOpen},
				{ID: "next", Name: "Next step", State: StopOpen},
			}), rx.Const("now")),
			Choose:      func(id string) { opened = append(opened, id) },
			ChooseLabel: kit.Lit("Open this step"),
			CanChoose:   func(id string) bool { return id != "now" },
		})
	})
	dom.Flush()
	// Even at rest on the unopenable current step, the link wrapper stays mounted (hidden) so height does not jump.
	wrappers := dom.QueryAll(`[data-hidden="true"]`)
	if len(wrappers) != 1 {
		t.Fatalf("expected 1 hidden link wrapper at rest, got %d", len(wrappers))
	}
	if ah, _ := wrappers[0].Attr("aria-hidden"); ah != "true" {
		t.Errorf("expected aria-hidden=true when hidden, got %q", ah)
	}
	btn := dom.QueryAll(`[data-hidden="true"] button`)[0]
	if ti, _ := btn.Attr("tabindex"); ti != "-1" {
		t.Errorf("expected tabindex=-1 when hidden, got %q", ti)
	}

	// Pointer enters showpiece, points at openable step "next", then leaves slider while moving toward the link.
	section := dom.QueryAll(`[data-showpiece="path"]`)[0]
	section.DispatchEventData("pointerenter", testkit.EventData{PointerType: "mouse"})
	slider := dom.QueryAll(`[role="slider"]`)[0]
	slider.KeyDown("ArrowRight")
	dom.Flush()
	if len(dom.QueryAll(`[data-hidden="false"]`)) != 1 {
		t.Fatalf("expected link wrapper visible when pointing at openable step")
	}
	slider.DispatchEventData("pointerleave", testkit.EventData{PointerType: "mouse"})
	dom.Flush()
	// Because pointer is still inside the showpiece, "Open this step" stays visible and opens "next".
	if len(dom.QueryAll(`[data-hidden="false"]`)) != 1 {
		t.Fatalf("expected link wrapper to stay visible while pointer moves inside showpiece")
	}
	dom.QueryAll(`[data-hidden="false"] button`)[0].Click()
	dom.Flush()
	if len(opened) != 1 || opened[0] != "next" {
		t.Fatalf("opened = %v, want [next]", opened)
	}
	// Leaving the showpiece hides the link again without unmounting it.
	section.DispatchEventData("pointerleave", testkit.EventData{PointerType: "mouse"})
	dom.Flush()
	if len(dom.QueryAll(`[data-hidden="true"]`)) != 1 {
		t.Fatalf("expected link wrapper hidden after leaving showpiece")
	}
}

func TestFilterDrawerFallsBackToLocalizedDone(t *testing.T) {
	bundle := Bundle()
	AddLanguage(bundle, "es", i18n.Catalog{Messages: map[string]string{"web.picture.stop.done": "Listo"}})
	for _, tc := range []struct {
		locale, want string
	}{
		{"en", "Done"},
		{"es", "Listo"},
	} {
		dom := testkit.Mount(t, func(ctx context.Context) h.Node {
			ctx = i18n.WithLocaleSignal(i18n.WithBundle(ctx, bundle), rx.New(tc.locale))
			f := &filters{rc: router.NewContext(router.New(), router.Location{Path: "/t"}), folded: rx.Const(false)}
			return f.drawer(ctx, "filters", func() {})
		})
		dom.Flush()
		if got := dom.Text(); !strings.Contains(got, tc.want) {
			t.Errorf("locale %s: the filter drawer says %q, want %q", tc.locale, got, tc.want)
		}
	}
}

func TestToasterFocusTargetRecoversRecreatedRow(t *testing.T) {
	show := rx.New(1)
	var rootRef, oldRowBtn, newRowBtn, otherRowBtn, h1Ref *h.ElRef
	dom := testkit.Mount(t, func(ctx context.Context) h.Node {
		rootRef = &h.ElRef{}
		h1Ref = &h.ElRef{}
		return h.Div(h.Ref(rootRef),
			h.Div(h.Data("page", ""), h.H1(h.Ref(h1Ref), h.TabIndex(-1), h.T("Transactions"))),
			h.Key(show.Get, func(_ context.Context, v int) h.Node {
				switch v {
				case 1:
					oldRowBtn = &h.ElRef{}
					return h.Div(h.Data("group", "g1"),
						h.Div(h.Data("row", "tx-1"), h.Button(h.Ref(oldRowBtn), h.ID("old-tx-1"), h.Data(controlKey, "title"), h.T("Coffee"))))
				case 2:
					newRowBtn = &h.ElRef{}
					return h.Div(h.Data("group", "g1"),
						h.Div(h.Data("row", "tx-1"), h.Button(h.Ref(newRowBtn), h.ID("new-tx-1"), h.Data(controlKey, "title"), h.T("Coffee"))))
				default:
					otherRowBtn = &h.ElRef{}
					return h.Div(h.Data("group", "g1"),
						h.Div(h.Data("row", "tx-2"), h.Button(h.Ref(otherRowBtn), h.ID("tx-2-btn"), h.Data(controlKey, "title"), h.T("Rent"))))
				}
			}),
		)
	})
	dom.Flush()
	m := &Toaster{region: rootRef}
	m.setLeft(oldRowBtn)
	if m.leftPlace != (place{group: "g1", row: "tx-1", control: "title"}) {
		t.Fatalf("leftPlace = %+v, want {g1 tx-1 title}", m.leftPlace)
	}
	// Recreate the same row (e.g. after pressing r): focusTarget should recover newRowBtn instead of h1.
	show.Set(2)
	dom.Flush()
	got := m.focusTarget(rootRef)
	if got == nil {
		t.Fatal("focusTarget returned nil after row recreation")
	}
	got.Focus()
	dom.Flush()
	if dom.FocusedID() != "new-tx-1" {
		t.Errorf("focused %q after row recreation, want new-tx-1", dom.FocusedID())
	}
	// Remove the row completely: focusTarget should fall back to the remaining row in the same group.
	show.Set(3)
	dom.Flush()
	got = m.focusTarget(rootRef)
	if got == nil {
		t.Fatal("focusTarget returned nil after row removal")
	}
	got.Focus()
	dom.Flush()
	if dom.FocusedID() != "tx-2-btn" {
		t.Errorf("focused %q after row removal, want tx-2-btn", dom.FocusedID())
	}
}

func TestEditorSummaryLinksAndDockAndCategorySignCSS(t *testing.T) {
	dockCSS := strings.ReplaceAll(css.RenderGlobalCSS(dockRules()), " ", "")
	if !strings.Contains(dockCSS, `form[role="alert"]button[type="button"]{display:inline-flex;align-items:center;min-block-size:max(1.5rem,24px)`) {
		t.Errorf("editorRules missing >=24px summary link height in:\n%s", dockCSS)
	}
	if !strings.Contains(dockCSS, `overflow-wrap:normal;word-break:normal`) {
		t.Errorf("dockRules missing non-breaking dock button rule in:\n%s", dockCSS)
	}
	choiceCSS := strings.ReplaceAll(css.RenderGlobalCSS(choiceRules()), " ", "")
	if !strings.Contains(choiceCSS, `span:has(>[data-category-sign]){display:inline-flex;align-items:center;justify-content:center`) {
		t.Errorf("choiceRules missing category-sign flex centering in:\n%s", choiceCSS)
	}
	mux := router.New()
	mux.Handle("/t", func(context.Context, *router.Context) h.Node {
		return h.Div(
			h.Div(dockButton.Sheet()),
			h.Div(rowStyle.Sheet()),
			h.Div(rowTitleStyle.Sheet()),
			h.Div(rowDetailsStyle.Sheet()),
			h.Div(briefFactsStyle.Sheet()),
			h.Span(choiceSignStyle.Sheet()),
		)
	})
	sheetCSS := strings.ReplaceAll(testkit.RenderSSR(t, app.New(mux), "/t").CSS, " ", "")
	if !strings.Contains(sheetCSS, "flex:00auto") {
		t.Errorf("dockButton should use flex: 0 0 auto in:\n%s", sheetCSS)
	}
	if !strings.Contains(sheetCSS, "@container(max-width:18rem)") {
		t.Errorf("rowstyle missing 18rem narrow title container query in:\n%s", sheetCSS)
	}
	// hyphens:auto must ONLY appear inside narrowList (18rem, added in 9ebc83e4e for nested rows on phones)
	// and slimList (14rem), never on base rowTitle/Details/BriefFacts or base rowStyle.
	if strings.Count(sheetCSS, "hyphens:auto") != 2 {
		t.Errorf("expected hyphens:auto only in narrowList and slimList (2 occurrences), got %d in:\n%s", strings.Count(sheetCSS, "hyphens:auto"), sheetCSS)
	}
	rowClass := rowStyle.Sheet().ClassName()
	for _, want := range []string{
		"@container(max-width:18rem){." + rowClass + "{word-break:normal;overflow-wrap:break-word;hyphens:auto;hyphenate-limit-chars:1254}}",
		"@container(max-width:14rem){." + rowClass + "{--moved:1;word-break:normal;overflow-wrap:break-word;hyphens:auto;",
	} {
		if !strings.Contains(sheetCSS, want) {
			t.Errorf("expected %q in:\n%s", want, sheetCSS)
		}
	}
}

func TestNarrowGroupHeadAndFigurelessRowMenuCSS(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return h.Div(
			h.Div(groupHeadStyle.Sheet()),
			h.Div(rowStyle.Sheet()),
			h.Div(rowTitleStyle.Sheet()),
			h.Div(rowMenuStyle.Sheet()),
		)
	})
	sheetCSS := strings.ReplaceAll(testkit.RenderSSR(t, app.New(mux), "/t").CSS, " ", "")
	// R7-7-2: groupHeadStyle must set --moved: 1 at 18rem so group notes drop below the moved total.
	if !strings.Contains(sheetCSS, "@container(max-width:18rem){."+groupHeadStyle.Sheet().ClassName()+"{--moved:1}}") {
		t.Errorf("groupHeadStyle missing --moved:1 in @container(max-width:18rem):\n%s", sheetCSS)
	}
	// R7-7-4: at 18rem, row menu, row title full-span, and --moved:1 only apply when data-figure="true".
	menuClass := rowMenuStyle.Sheet().ClassName()
	if strings.Contains(sheetCSS, "@container(max-width:18rem){."+menuClass+"{grid-row:2}}") {
		t.Errorf("rowMenuStyle must not unconditionally move to grid-row:2 at 18rem without data-figure=\"true\":\n%s", sheetCSS)
	}
	if !strings.Contains(sheetCSS, "@container(max-width:18rem){."+menuClass+`[data-figure="true"]{grid-row:2}}`) {
		t.Errorf("rowMenuStyle must move to grid-row:2 at 18rem when data-figure=\"true\":\n%s", sheetCSS)
	}
	titleClass := rowTitleStyle.Sheet().ClassName()
	if !strings.Contains(sheetCSS, "@container(max-width:18rem){."+titleClass+`[data-figure="true"]{grid-column:2/-1}}`) {
		t.Errorf("rowTitleStyle must span 2/-1 at 18rem only when data-figure=\"true\":\n%s", sheetCSS)
	}
	rowClass := rowStyle.Sheet().ClassName()
	if !strings.Contains(sheetCSS, "@container(max-width:18rem){."+rowClass+`[data-figure="true"]{--moved:1}}`) {
		t.Errorf("rowStyle must set --moved:1 at 18rem only when data-figure=\"true\":\n%s", sheetCSS)
	}
}

func TestPeriodAndSmartTooltipReactToLocaleSignal(t *testing.T) {
	bundle := Bundle()
	AddLanguage(bundle, "es", i18n.Catalog{Messages: map[string]string{
		"web.smart":        "Sugerido por Smart+",
		"web.period.month": "Mes",
	}})
	today := rx.Const(time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC))
	var appCtx context.Context
	dom := testkit.Mount(t, func(ctx context.Context) h.Node {
		ctx = i18n.WithBundle(ctx, bundle)
		ctx = i18n.WithLocaleSignal(ctx, rx.New("en"))
		ctx = Provide(ctx, &Runtime{Commits: rx.New(uint64(0))})
		appCtx = ctx
		rc := router.NewContext(router.New(), router.Location{Path: "/budgets"})
		act := Smart(ctx, widgets.Action{ID: "suggest", Label: kit.Lit("Suggest")})
		return h.Div(
			Period(ctx, rc, PeriodOpts{Today: today}),
			Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: act.ID, Attrs: act.Attrs}, Label: act.Label}),
		)
	})
	dom.Flush()
	if got := dom.QueryAll(`[aria-live]`)[0].Text(); got != "December 2026" {
		t.Fatalf("initial period = %q, want December 2026", got)
	}
	if title, _ := dom.QueryAll(`[data-smart="true"]`)[0].Attr("title"); title != "Suggested by Smart+" {
		t.Fatalf("initial smart title = %q, want Suggested by Smart+", title)
	}
	// Switching locale after mount must immediately update both Period and Smart+ tooltip.
	i18n.SetLocale(appCtx, "es")
	dom.Flush()
	if got := dom.QueryAll(`[aria-live]`)[0].Text(); got != "diciembre de 2026" {
		t.Errorf("spanish period = %q, want diciembre de 2026", got)
	}
	if title, _ := dom.QueryAll(`[data-smart="true"]`)[0].Attr("title"); title != "Sugerido por Smart+" {
		t.Errorf("spanish smart title = %q, want Sugerido por Smart+", title)
	}
}

// R6-L5: the panel under a chosen goal shares the goal row's left padding, and the end label pill blends
// with the chosen row's hover surface instead of showing a lighter patch.
func TestChosenWayAlignsUnderPanelAndBlendsEndLabel(t *testing.T) {
	cssOf := func(sheet css.Sheet) string {
		var all string
		for _, entry := range sheet.StyleEntries() {
			all += strings.ReplaceAll(entry.CSS, " ", "")
		}
		return all
	}
	if got := cssOf(wayUnder.Sheet()); !strings.Contains(got, "padding:var(--fw-space-sm)var(--fw-space-xs)") {
		t.Errorf("wayUnder should match wayRow inline padding (--fw-space-xs), got %q", got)
	}
	if got := cssOf(wayRow.Sheet()); !strings.Contains(got, "--way-end-bg:var(--fw-surface-hover)") {
		t.Errorf("wayRow should set --way-end-bg for hover/chosen rows, got %q", got)
	}
	if got := cssOf(wayEnd.Sheet()); !strings.Contains(got, "var(--way-end-bg,var(--fw-surface-elev))") {
		t.Errorf("wayEnd should inherit --way-end-bg for chosen rows, got %q", got)
	}
}

// R6-L7 & R7: Filters uses a bounded inline minimum (min(12rem, 100%)) with flex: 1 1 0% so
// sibling toolbar buttons like "Select" stay on the same line at 768 and 1024 px, while vertical
// flex columns (widgets.Stack on Documents, Studio Figures, Rules, Activity) do not inherit a
// 12rem (192px) vertical flex-basis that leaves an empty gap above the search bar.
func TestFiltersUsesBoundedFlexBasis(t *testing.T) {
	var all string
	for _, entry := range filtersStyle.Sheet().StyleEntries() {
		all += strings.ReplaceAll(entry.CSS, " ", "")
	}
	if strings.Contains(all, "flex:1112rem") {
		t.Errorf("filtersStyle must not set a 12rem flex-basis (inflates height to 192px in column stacks), got %q", all)
	}
	if !strings.Contains(all, "flex:110%") || !strings.Contains(all, "min-inline-size:min(12rem,100%)") {
		t.Errorf("filtersStyle should have flex: 1 1 0%% and min-inline-size: min(12rem, 100%%), got %q", all)
	}
}
