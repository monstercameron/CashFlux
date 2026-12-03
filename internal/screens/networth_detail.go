// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/attribution"
	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// The DETAIL view: the full balance sheet as a numbered document, following the
// Reports full-report conventions (numbered sections, a chip index that jumps
// between them) because these sections ARE a sequence a reader walks — where
// you stand, what changed, what you own, what you owe, the history, the health.
//
// Every figure here comes from the SAME nwsView the Glance view reads, which is
// the mechanical reason the two views cannot disagree. Nothing is capped: where
// Glance summarizes, Detail enumerates.

// nwsDetailSections are the numbered sections, in reading order. Kept as data
// so the index and the document can never fall out of step.
var nwsDetailSections = []struct{ ID, Num, TitleKey string }{
	{"nws-00", "00", "nws.secStand"},
	{"nws-01", "01", "nws.secChanged"},
	{"nws-02", "02", "nws.secOwn"},
	{"nws-03", "03", "nws.secOwe"},
	{"nws-04", "04", "nws.secHistory"},
	{"nws-05", "05", "nws.secHealth"},
}

// nwsIndex is the sticky chip index: where you are in the document, and the way
// back out of it. Items are buttons that scroll their section into view rather
// than hash anchors, which would push a fragment URL through the SPA router.
//
// Detail is a long document, and a reader deep inside it needs three things the
// first version did not provide: to land on a section's TITLE rather than
// mid-chart behind the fixed header (fixed with scroll-margin-top on the
// sections), to see which section they are currently in (the scroll-spy below
// marks it .is-current), and to get back to the top or to Glance without
// hunting for a control that has scrolled away.
func nwsIndex(onGlance ui.Handler) ui.Node {
	scrollTo := func(id string) func() {
		return func() {
			if el := js.Global().Get("document").Call("getElementById", id); el.Truthy() {
				el.Call("scrollIntoView", map[string]any{"behavior": "smooth", "block": "start"})
			}
		}
	}
	item := func(id, num, key string) ui.Node {
		label := uistate.T(key)
		return Button(css.Class("nws-idx"), Type("button"),
			Attr("data-testid", "nws-idx-"+num), Attr("data-section", id),
			Title(label), OnClick(scrollTo(id)),
			Span(css.Class("nws-idx-num"), num),
			Span(css.Class("nws-idx-label"), label),
		)
	}
	// Written out rather than looped: On* prop options register hooks, which must
	// sit at stable render positions (CLAUDE.md, "CRITICAL gotchas").
	sec := nwsDetailSections
	return Nav(css.Class("nws-index"), Attr("data-testid", "nws-index"),
		Attr("aria-label", uistate.T("nws.indexAria")),
		item(sec[0].ID, sec[0].Num, sec[0].TitleKey),
		item(sec[1].ID, sec[1].Num, sec[1].TitleKey),
		item(sec[2].ID, sec[2].Num, sec[2].TitleKey),
		item(sec[3].ID, sec[3].Num, sec[3].TitleKey),
		item(sec[4].ID, sec[4].Num, sec[4].TitleKey),
		item(sec[5].ID, sec[5].Num, sec[5].TitleKey),
		Span(css.Class("nws-idx-sep"), Attr("aria-hidden", "true")),
		Button(css.Class("nws-idx", "nws-idx-back"), Type("button"),
			Attr("data-testid", "nws-idx-top"), Title(uistate.T("nws.backTop")),
			OnClick(scrollTo("nws-00")),
			Span(Attr("aria-hidden", "true"), "↑ "), uistate.T("nws.backTop")),
		Button(css.Class("nws-idx", "nws-idx-back"), Type("button"),
			Attr("data-testid", "nws-idx-glance"), Title(uistate.T("nws.backGlanceTitle")),
			OnClick(onGlance), uistate.T("nws.backGlance")),
	)
}

// THE HEADER OFFSET — one number, three consumers.
//
// The global top bar is sticky at top 0 and about 101px tall (more when it
// folds to two rows at narrow widths). Everything that positions against the
// document's top edge has to clear it, and three separate places were doing
// that with three different literals: the index parked itself at top 4px (so
// it sat UNDER the header and vanished while scrolling), sections used an 88px
// scroll-margin, and the scroll-spy used a 170px band. Three numbers that must
// agree and had no way to.
//
// So it is measured once, from the header itself rather than hardcoded, and
// published as a CSS variable the stylesheet and the spy both read. The header
// changes height at narrow widths, which is exactly why measuring beats a
// constant.

// The two published measurements. --nws-header is the sticky header alone,
// which is what the index hangs below. --nws-navstack is header + index + a
// little air: the line a section's title must clear, which is therefore ALSO
// where a jumped-to section lands and ALSO where the scroll-spy's band sits.
// Those last three are one number by construction rather than by agreement —
// when the band was merely "about right" it read 144 against a landing offset
// of 160, so a section you had just jumped to was not yet reported as current.
const (
	nwsNavOffsetVar = "--nws-header"
	nwsNavStackVar  = "--nws-navstack"
	// nwsNavSlack is the gap between the index and the title it must not cover.
	nwsNavSlack = 14.0
)

// nwsNavStack is the offset every "top of the document" measurement uses.
func nwsNavStack() float64 { return nwsHeaderHeight() + nwsIndexHeight() + nwsNavSlack }

// nwsHeaderHeight measures the sticky global header, falling back to a sane
// desktop value if it cannot be found.
func nwsHeaderHeight() float64 {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		return 101
	}
	el := doc.Call("querySelector", ".topbar")
	if !el.Truthy() {
		return 101
	}
	h := el.Call("getBoundingClientRect").Get("height").Float()
	if h <= 0 {
		return 101
	}
	return h
}

// nwsIndexHeight measures the sticky section index, which sits directly under
// the header and shares responsibility for how far down the "current" band
// starts. It wraps to two rows at narrow widths, so it is measured too.
func nwsIndexHeight() float64 {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		return 48
	}
	el := doc.Call("querySelector", ".nws-index")
	if !el.Truthy() {
		return 48
	}
	h := el.Call("getBoundingClientRect").Get("height").Float()
	if h <= 0 {
		return 48
	}
	return h
}

// nwsWriteNavVars publishes the current measurements. Called from the effect
// below and again from the scroll-spy, because the index is part of the sum and
// the index does not exist until Detail is on screen — measuring only at mount
// meant publishing a fallback and never correcting it.
func nwsWriteNavVars() {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		return
	}
	st := doc.Get("documentElement").Get("style")
	st.Call("setProperty", nwsNavOffsetVar, fmt.Sprintf("%.0fpx", nwsHeaderHeight()))
	st.Call("setProperty", nwsNavStackVar, fmt.Sprintf("%.0fpx", nwsNavStack()))
}

// nwsPublishNavOffset writes the measured offsets onto the document root and
// keeps them current as the window resizes. `view` is a dependency so switching
// between Glance and Detail re-measures: the index only exists in Detail, and it
// is part of the sum.
func nwsPublishNavOffset(view string) {
	ui.UseEffect(func() func() {
		doc := js.Global().Get("document")
		win := js.Global().Get("window")
		if !doc.Truthy() || !win.Truthy() {
			return nil
		}
		nwsWriteNavVars()
		cb := js.FuncOf(func(js.Value, []js.Value) any { nwsWriteNavVars(); return nil })
		win.Call("addEventListener", "resize", cb)
		return func() {
			win.Call("removeEventListener", "resize", cb)
			cb.Release()
		}
	}, []any{view})
}

// nwsScrollSpy marks the section the reader is currently inside, so a long
// document never loses its place. It toggles the class directly on the DOM
// rather than through state, so scrolling never re-renders the document. Detail
// only; Glance has no index.
func nwsScrollSpy(active bool) {
	ui.UseEffect(func() func() {
		if !active {
			return nil
		}
		doc := js.Global().Get("document")
		ioCtor := js.Global().Get("IntersectionObserver")
		if !doc.Truthy() || !ioCtor.Truthy() {
			return nil
		}
		var secs []js.Value
		for _, s := range nwsDetailSections {
			if el := doc.Call("getElementById", s.ID); el.Truthy() {
				secs = append(secs, el)
			}
		}
		if len(secs) == 0 {
			return nil
		}
		apply := func() {
			// Re-publish before reading: a wrapped index or a folded header
			// changes the sum, and the spy is the one thing that runs on every
			// layout change.
			nwsWriteNavVars()
			// Current = the last section whose heading has reached the band just
			// under the sticky index: the greatest top still above it. The band
			// is the MEASURED header plus the index that sits below it, not a
			// literal — a fixed 170 reported "What you owe" while History filled
			// the screen, because it did not know how tall the header was.
			// The SAME number a jumped-to section lands on, plus a pixel of
			// tolerance for sub-pixel scroll positions.
			band := nwsNavStack() + 1
			cur := secs[0].Get("id").String()
			best := -1e18
			for _, el := range secs {
				top := el.Call("getBoundingClientRect").Get("top").Float()
				if top <= band && top > best {
					best, cur = top, el.Get("id").String()
				}
			}
			items := doc.Call("querySelectorAll", ".nws-idx[data-section]")
			for i := 0; i < items.Get("length").Int(); i++ {
				it := items.Call("item", i)
				on := it.Call("getAttribute", "data-section").String() == cur
				it.Get("classList").Call("toggle", "is-current", on)
				// Where you are is announced, not only tinted: a reader on a
				// screen reader gets the same "you are here" the sighted
				// reader gets from the highlight.
				if on {
					it.Call("setAttribute", "aria-current", "location")
				} else {
					it.Call("removeAttribute", "aria-current")
				}
			}
		}
		cb := js.FuncOf(func(js.Value, []js.Value) any { apply(); return nil })
		io := ioCtor.New(cb, map[string]any{"rootMargin": "-150px 0px -55% 0px", "threshold": 0})
		for _, el := range secs {
			io.Call("observe", el)
		}
		// The observer only reports a section entering or leaving its band, which
		// can last happen part-way through a jump and leave the previous section
		// marked. Following the scroll itself settles on where the reader ends up.
		scroller := doc.Call("getElementById", "main")
		if scroller.Truthy() {
			scroller.Call("addEventListener", "scroll", cb, map[string]any{"passive": true})
		}
		apply()
		return func() {
			io.Call("disconnect")
			if scroller.Truthy() {
				scroller.Call("removeEventListener", "scroll", cb)
			}
			cb.Release()
		}
	}, "nws-spy|"+boolStr(active))
}

// nwsDetailSection is one numbered document section.
func nwsDetailSection(id, num, title, note string, action, body ui.Node) ui.Node {
	if action == nil {
		action = Fragment()
	}
	args := []any{css.Class("nws-section"), Attr("id", id), Attr("data-testid", id),
		Div(css.Class("nws-sec-head"),
			Div(css.Class("nws-dsec-head"),
				Span(css.Class("nws-dsec-num"), num),
				H2(css.Class("nws-sec-title"), title),
			),
			action,
		),
	}
	if note != "" {
		args = append(args, P(css.Class("nws-sec-note"), note))
	}
	args = append(args, body)
	return Div(args...)
}

// nwsMoneyCell renders one right-aligned figure cell.
func nwsMoneyCell(minor int64, base string) ui.Node {
	return Td(css.Class("nws-num"), fmtMoney(money.New(minor, base)))
}

// nwsSignedCell renders a signed movement, toned only when it is a gain — a
// negative movement is stated plainly rather than alarmed about.
func nwsSignedCell(minor int64, base string) ui.Node {
	sign := "+"
	if minor < 0 {
		sign = "−"
	}
	cls := "nws-num"
	if minor > 0 {
		cls += " " + tw.ColorClass("text-up")
	}
	return Td(ClassStr(cls), sign+fmtMoney(money.New(absMinor(minor), base)))
}

func nwsWindowMoveCell(row nwsAcctRow, base string) ui.Node {
	if !row.WindowKnown {
		return Td(css.Class("nws-num", tw.TextDim), "—")
	}
	return nwsSignedCell(row.MoveMinor, base)
}

// nwsStandSection (00) states the balance sheet as three figures and nothing else.
func nwsStandSection(v nwsView) ui.Node {
	p := v.Latest()
	body := Div(css.Class("nws-scroll"),
		Table(css.Class("nws-table"), Attr("data-testid", "nws-stand-table"),
			Tbody(
				Tr(Td(uistate.T("accounts.assets")), nwsMoneyCell(p.AssetsMinor, v.Base)),
				Tr(Td(uistate.T("dashboard.liabilities")), nwsMoneyCell(p.LiabilitiesMinor, v.Base)),
				Tr(css.Class("nws-total"),
					Td(uistate.T("dashboard.netWorth")),
					Td(css.Class("nws-num"), Attr("data-testid", "nws-detail-net"),
						fmtMoney(money.New(p.NetMinor, v.Base))),
				),
			),
		),
	)
	return nwsDetailSection("nws-00", "00", uistate.T("nws.secStand"), uistate.T("nws.secStandNote"), nil, body)
}

// nwsChangedSection (01) carries the full bridge — every leg with what it
// contains and the residual stated outright — plus every account that moved.
func nwsChangedSection(v nwsView) ui.Node {
	if v.BridgeErr != nil {
		return nwsDetailSection("nws-01", "01", uistate.T("nws.secChanged"),
			uistate.T("nws.secChangedNote", nwsWindowSpan(v.Months)), nil,
			P(css.Class("nws-drill-note"), Attr("data-testid", "nws-bridge-unavailable"), uistate.T("nws.windowUnavailable")))
	}
	b := v.Bridge
	rows := []any{}
	for _, k := range attribution.BridgeLegOrder {
		amt := b.Leg(k)
		if amt == 0 && k != attribution.LegResidual {
			continue
		}
		rows = append(rows, ui.CreateElement(nwsDrillRow, nwsDrillRowProps{
			TestID: "nws-leg-row", DataKey: "data-leg", DataVal: string(k),
			Label: nwsLegLabel(k), Span: 2,
			Cells: []ui.Node{
				Fragment(Div(nwsLegLabel(k)),
					Div(css.Class("nws-sec-note"), Style(map[string]string{"margin": "0"}), nwsLegExplain(k))),
				nwsSignedCell(amt, v.Base),
			},
			Panel: nwsLegPanel(k, v),
		}))
	}
	legTable := Div(css.Class("nws-scroll"),
		Table(css.Class("nws-table"), Attr("data-testid", "nws-bridge-table"),
			Thead(Tr(Th(uistate.T("nws.colLeg")), Th(css.Class("nws-num"), uistate.T("nws.colEffect")))),
			Tbody(Tr(Attr("data-testid", "nws-leg-row"), Attr("data-leg", "start"),
				Td(uistate.T("nws.legStart")), nwsMoneyCell(b.StartMinor, v.Base))),
			Fragment(rows...),
			Tbody(Tr(css.Class("nws-total"), Attr("data-testid", "nws-leg-row"), Attr("data-leg", "end"),
				Td(uistate.T("nws.legEnd")),
				Td(css.Class("nws-num"), Attr("data-testid", "nws-detail-bridge-end"),
					fmtMoney(money.New(b.EndMinor, v.Base))))),
		),
	)

	movers := v.Movers()
	var moverBody ui.Node
	if len(movers) == 0 {
		moverBody = P(css.Class("empty"), uistate.T("nws.moversEmpty"))
	} else {
		mrows := make([]any, 0, len(movers))
		for _, m := range movers {
			row := m
			mrows = append(mrows, ui.CreateElement(nwsDrillRow, nwsDrillRowProps{
				TestID: "nws-mover-row", DataKey: "data-account", DataVal: row.Acct.ID,
				Label: row.Acct.Name, Span: 3,
				Cells: []ui.Node{
					Text(row.Acct.Name),
					Td(selectorTypeLabel(row.Acct.Type)),
					nwsWindowMoveCell(row, v.Base),
				},
				Panel: nwsAccountPanel(row, v),
			}))
		}
		moverBody = Div(css.Class("nws-scroll"),
			Table(css.Class("nws-table"), Attr("data-testid", "nws-movers-table"),
				Thead(Tr(Th(uistate.T("nws.colAccount")), Th(uistate.T("nws.colKind")),
					Th(css.Class("nws-num"), uistate.T("nws.colMoved")))),
				Fragment(mrows...),
			),
		)
	}

	body := Fragment(
		nwsBridge(v),
		legTable,
		H3(css.Class("nws-sec-title"), Style(map[string]string{"margin": "var(--space-4) 0 var(--space-2)"}), uistate.T("nws.moversTitle")),
		P(css.Class("nws-sec-note"), uistate.T("nws.moversNote", len(movers))),
		moverBody,
	)
	return nwsDetailSection("nws-01", "01", uistate.T("nws.secChanged"),
		uistate.T("nws.secChangedNote", nwsWindowSpan(v.Months)), nwsBridgeExplain(), body)
}

// nwsSideSection renders §02 / §03: a side's composition followed by EVERY
// account on that side. Shares are normalized WITHIN the side, so the largest
// holding sets the scale for its own side only.
func nwsSideSection(v nwsView, asset bool) ui.Node {
	p := v.Latest()
	var (
		order  []balancesheet.Bucket
		total  int64
		rows   []nwsAcctRow
		id     = "nws-03"
		num    = "03"
		titleK = "nws.secOwe"
		noteK  = "nws.secOweNote"
	)
	if asset {
		order, total, rows = balancesheet.AssetBuckets, p.AssetsMinor, v.Assets()
		id, num, titleK, noteK = "nws-02", "02", "nws.secOwn", "nws.secOwnNote"
	} else {
		order, total, rows = balancesheet.LiabilityBuckets, p.LiabilitiesMinor, v.Liabilities()
	}
	amounts := p.Liabilities
	if asset {
		amounts = p.Assets
	}

	// Largest-remainder shares on both tables below, so each column of
	// percentages adds to exactly 100 rather than to 98 or 99.
	compParts := make([]int64, len(order))
	for i, bkt := range order {
		compParts[i] = amounts[bkt]
	}
	compShares := balancesheet.Shares(compParts, total)

	compRows := []any{}
	for i, bkt := range order {
		amt := amounts[bkt]
		if amt == 0 {
			continue
		}
		share := compShares[i]
		compRows = append(compRows, Tr(Attr("data-testid", "nws-comp-row"),
			Td(nwsBucketLabel(bkt)),
			Td(nwsShareBar(share, asset)),
			Td(css.Class("nws-num"), fmt.Sprintf("%d%%", share)),
			nwsMoneyCell(amt, v.Base),
		))
	}

	acctParts := make([]int64, len(rows))
	for i, r := range rows {
		acctParts[i] = r.SideMinor
	}
	acctShares := balancesheet.Shares(acctParts, total)

	acctRows := []any{}
	for i, r := range rows {
		share := acctShares[i]
		row := r
		acctRows = append(acctRows, ui.CreateElement(nwsDrillRow, nwsDrillRowProps{
			TestID: "nw-acct-row", DataKey: "data-account", DataVal: row.Acct.ID,
			Label: row.Acct.Name, Span: 5,
			Cells: []ui.Node{
				Text(row.Acct.Name),
				Td(selectorTypeLabel(row.Acct.Type)),
				Td(nwsShareBar(share, asset)),
				nwsMoneyCell(row.SideMinor, v.Base),
				nwsWindowMoveCell(row, v.Base),
			},
			Panel: nwsAccountPanel(row, v),
		}))
	}

	var action ui.Node
	if asset {
		action = A(css.Class("btn", "btn-sm"), Href(uistate.RoutePath("/accounts")),
			Attr("data-testid", "networth-drill"), uistate.T("reports.viewAccounts"))
	} else {
		action = A(css.Class("btn", "btn-sm"), Href(uistate.RoutePath("/debt")),
			Attr("data-testid", "nw-owe-drill"), uistate.T("nw.viewDebts"))
	}

	var body ui.Node
	if len(rows) == 0 {
		empty := P(css.Class("empty"), uistate.T("nw.ownEmpty"))
		if !asset {
			empty = P(css.Class("empty"), Attr("data-testid", "nw-debt-free"), uistate.T("nw.debtFree"))
		}
		body = empty
	} else {
		body = Fragment(
			Div(css.Class("nws-scroll"),
				Table(css.Class("nws-table"),
					Thead(Tr(Th(uistate.T("nws.colGroup")), Th(""), Th(css.Class("nws-num"), uistate.T("nws.colShare")),
						Th(css.Class("nws-num"), uistate.T("nws.colAmount")))),
					Tbody(compRows...),
				),
			),
			// Every account on this side, listed. No "+2 more".
			P(css.Class("nws-sec-note"), Style(map[string]string{"margin": "var(--space-4) 0 var(--space-2)"}),
				uistate.T("nws.sideAccounts", len(rows))),
			Div(css.Class("nws-scroll"),
				Table(css.Class("nws-table"),
					Thead(Tr(Th(uistate.T("nws.colAccount")), Th(uistate.T("nws.colKind")), Th(""),
						Th(css.Class("nws-num"), uistate.T("nws.colAmount")),
						Th(css.Class("nws-num"), uistate.T("nws.colMoved")))),
					Fragment(acctRows...),
				),
			),
		)
	}
	return nwsDetailSection(id, num, uistate.T(titleK),
		uistate.T(noteK, fmtMoney(money.New(total, v.Base))), action, body)
}

// nwsShareBar delegates to the shared uiw.ProgressBar component.
func nwsShareBar(share int64, asset bool) ui.Node {
	tone := "bg-up"
	if !asset {
		tone = "bg-down"
	}
	return uiw.ProgressBar(uiw.ProgressBarProps{
		Percent: int(share),
		Tone:    tone,
		Class:   "nws-share",
	})
}

// nwsHistorySection (04) is the window month by month: the mirrored chart
// again, then the figures behind it.
func nwsHistorySection(v nwsView) ui.Node {
	if v.SeriesErr != nil {
		return nwsDetailSection("nws-04", "04", uistate.T("nws.secHistory"),
			uistate.T("nws.secHistoryNote"), nil,
			P(css.Class("nws-drill-note"), Attr("data-testid", "nws-history-unavailable"), uistate.T("networth.unavailable")))
	}
	body := Fragment(
		nwsSides(v),
		nwsMilestones(v),
		ui.CreateElement(nwsHistoryTable, nwsHistoryTableProps{View: v}),
	)
	return nwsDetailSection("nws-04", "04", uistate.T("nws.secHistory"),
		uistate.T("nws.secHistoryNote"), nwsSidesExplain(), body)
}

// nwsHistoryTableProps carries the shared view into the table expander.
type nwsHistoryTableProps struct{ View nwsView }

// nwsHistoryTable is the month-by-month figures, behind an expander.
//
// The GRAPH is the presentation of this section and the table is its precision
// layer. It used to be the other way round by sheer length: a thirty-row table
// beneath a chart makes the chart read as a header and the table as the
// content, which is not what a history section is for.
//
// The table is collapsed, NOT deleted. It is what lets a reader take an exact
// figure off the page and it is the chart's companion text — a chart-only
// section would trade a real precision and accessibility virtue for tidiness.
// The control states the honest total, so nothing is hidden, only folded.
func nwsHistoryTable(p nwsHistoryTableProps) ui.Node {
	v := p.View
	open := ui.UseState(false)
	toggle := ui.UseEvent(Prevent(func() { open.Set(!open.Get()) }))

	label := uistate.T("nws.historyShow", len(v.Points))
	if open.Get() {
		label = uistate.T("nws.historyHide")
	}
	rows := make([]any, 0, len(v.Points))
	if open.Get() {
		for _, pt := range v.Points {
			// The table sets its OWN date format. It used to borrow the chart's
			// thinned axis captions and fall back to a different format wherever
			// one was blank, which mixed "Jul 21" and "Sep 2021" down the same
			// column. A cell has no width pressure and must not inherit an
			// axis's density compromises.
			rows = append(rows, Tr(Attr("data-testid", "nws-history-row"),
				Td(pt.At.Format("Jan 2006")),
				nwsMoneyCell(pt.AssetsMinor, v.Base),
				nwsMoneyCell(pt.LiabilitiesMinor, v.Base),
				nwsMoneyCell(pt.NetMinor, v.Base),
			))
		}
	}
	return Div(css.Class("nws-history"), Style(map[string]string{"margin-top": "var(--space-4)"}),
		Button(css.Class("nws-milestones-more"), Type("button"),
			Attr("data-testid", "nws-history-toggle"),
			Attr("aria-expanded", boolStr(open.Get())),
			Attr("aria-controls", "nws-history-table"),
			OnClick(toggle), label),
		If(open.Get(), Div(css.Class("nws-scroll"), Style(map[string]string{"margin-top": "var(--space-2)"}),
			Table(css.Class("nws-table"), Attr("id", "nws-history-table"),
				Attr("data-testid", "nws-history-table"),
				Caption(css.Class("sr-only"), uistate.T("nws.historyCaption")),
				Thead(Tr(Th(Attr("scope", "col"), uistate.T("nws.colWhen")),
					Th(css.Class("nws-num"), Attr("scope", "col"), uistate.T("accounts.assets")),
					Th(css.Class("nws-num"), Attr("scope", "col"), uistate.T("dashboard.liabilities")),
					Th(css.Class("nws-num"), Attr("scope", "col"), uistate.T("dashboard.netWorth")))),
				Tbody(rows...),
			),
		)),
	)
}

// nwsHealthSection (05) restates every ratio with its definition alongside its
// reading, so the interpretation on the Glance view can be checked rather than
// merely trusted.
func nwsHealthSection(v nwsView) ui.Node {
	defs := Div(css.Class("nws-scroll"),
		Table(css.Class("nws-table"), Attr("data-testid", "nws-ratio-table"),
			Thead(Tr(Th(uistate.T("nws.colRatio")), Th(uistate.T("nws.colMeans")),
				Th(css.Class("nws-num"), uistate.T("nws.colNow")))),
			Tbody(
				Tr(Td(uistate.T("nws.ratioLiquid")), Td(uistate.T("nws.ratioLiquidDef")),
					Td(css.Class("nws-num"), nwsPctText(v.Health.LiquidShare))),
				Tr(Td(uistate.T("nws.ratioRunway")), Td(uistate.T("nws.ratioRunwayDef")),
					Td(css.Class("nws-num"), nwsRunwayText(v.Health))),
				Tr(Td(uistate.T("nws.ratioDebt")), Td(uistate.T("nws.ratioDebtDef")),
					Td(css.Class("nws-num"), nwsPctText(v.Health.DebtToAsset))),
			),
		),
	)
	return nwsDetailSection("nws-05", "05", uistate.T("nws.secHealth"),
		uistate.T("nws.secHealthNote"), nil, Fragment(nwsRatioCards(v), defs))
}

// nwsMilestoneLine phrases one event. Each kind gets its OWN sentence, because
// "passed $100,000" and "fell to $80,000 from a high of $100,000" are different
// facts and flattening them into one template is how the list stopped being
// readable in the first place.
func nwsMilestoneLine(m balancesheet.Milestone, v nwsView, when string) string {
	amt := func(minor int64) string { return fmtMoney(money.New(minor, v.Base)) }
	switch m.Kind {
	case balancesheet.MilestoneKindPositive:
		return uistate.T("nws.milestonePos", when)
	case balancesheet.MilestoneKindNegative:
		return uistate.T("nws.milestoneNeg", when)
	case balancesheet.MilestoneKindHigh:
		return uistate.T("nws.milestoneHigh", amt(m.ValueMinor), when)
	case balancesheet.MilestoneKindReversal:
		return uistate.T("nws.milestoneReversal", amt(m.FromMinor), amt(m.ValueMinor), when)
	case balancesheet.MilestoneKindThreshold:
		if m.Up {
			return uistate.T("nws.milestoneUp", amt(m.ValueMinor), when)
		}
		return uistate.T("nws.milestoneDown", amt(m.ValueMinor), when)
	}
	return ""
}

// nwsMilestones lists what actually happened to net worth over the window: the
// round figures it passed, its high, its falls, and every crossing of zero in
// BOTH directions — a page that only ever congratulates is a trophy cabinet,
// not a record of what happened.
//
// The most recent few show by default and the rest sit behind an expander that
// states the honest total. That is a disclosure, not a cap: "+2 more" is banned
// on this page, but so is thirty-two rows of a five-year run, which reads as an
// event log and costs the section the trust it is here to earn.
func nwsMilestones(v nwsView) ui.Node {
	return ui.CreateElement(nwsMilestoneList, nwsMilestoneListProps{View: v})
}

// nwsMilestoneListProps carries the shared view into the expander component.
type nwsMilestoneListProps struct{ View nwsView }

// nwsMilestoneList owns the open/closed hook, so the toggle sits at a stable
// call-site rather than inside a section builder.
func nwsMilestoneList(p nwsMilestoneListProps) ui.Node {
	v := p.View
	open := ui.UseState(false)
	toggle := ui.UseEvent(Prevent(func() { open.Set(!open.Get()) }))

	ms := balancesheet.Milestones(v.Points)
	whenOf := func(i int) string {
		if i < len(v.Points) {
			return v.Points[i].At.Format("January 2006")
		}
		return ""
	}
	// Closed by default. THE PACE RAIL above the chart is now the milestone
	// treatment — it marks each crossing where it happened and shows how long
	// each leg took, which is the reading a household wants. This list is here
	// for completeness only, so it opens on request and never as the default
	// presentation.
	shown := []balancesheet.Milestone(nil)
	if open.Get() {
		shown = ms
	}
	items := make([]ui.Node, 0, len(shown))
	for _, m := range shown {
		cls := "nws-milestone"
		if !m.Up {
			cls += " is-down"
		}
		items = append(items, Li(ClassStr(cls), Attr("data-testid", "nws-milestone"),
			nwsMilestoneLine(m, v, whenOf(m.AtIndex))))
	}
	label := uistate.T("nws.milestonesShowAll", len(ms))
	if open.Get() {
		label = uistate.T("nws.milestonesHide")
	}
	return Div(css.Class("nws-milestones"),
		IfElse(len(ms) == 0,
			P(css.Class("nws-sec-note"), Attr("data-testid", "nws-milestones-none"), uistate.T("nws.milestonesNone")),
			Button(css.Class("nws-milestones-more"), Type("button"),
				Attr("data-testid", "nws-milestones-more"),
				Attr("aria-expanded", boolStr(open.Get())),
				OnClick(toggle), label)),
		If(len(items) > 0, Ul(css.Class("nws-milestone-list"),
			Style(map[string]string{"margin-top": "var(--space-2)"}), items)),
	)
}
