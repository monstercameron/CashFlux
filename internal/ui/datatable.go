// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"strconv"

	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/textutil"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// AllPageSize is the page-size value the pager emits for "show all". Callers map
// it to their own "all" sentinel (e.g. txnfilter.PageSizeAll).
const AllPageSize = -1

// Column describes one DataTable header. A non-empty SortKey makes the column a
// click-to-sort header; Class is applied to the <th> (e.g. for right-alignment);
// Head, when set, replaces the plain label (e.g. a select-all checkbox).
type Column struct {
	Key     string // optional stable key for user column resizing (e.g. "account")
	Label   string
	SortKey string
	Class   string
	WidthPx int // optional user-resized width in CSS px (0 = CSS default)
	Head    ui.Node
}

// DataTableProps configures a reusable sortable, paginated data table. The caller
// renders the body rows (so each screen keeps its own per-row cells/controls);
// this component owns the chrome: the semantic table, the sortable column headers
// (with aria-sort + caret), and the pagination footer.
type DataTableProps struct {
	// Class is extra CSS classes on the <table> (e.g. "txn-table").
	Class     string   // extra class on the <table> (e.g. "txn-table")
	AriaLabel string   // optional aria-label on the <table>
	TestID    string   // optional data-testid on the <table>
	Columns   []Column // header columns, in order
	Body      any      // the <tr> rows for the current page (e.g. a MapKeyed result)
	Foot      ui.Node  // optional <tfoot> node rendered after <tbody>

	// StickyHead pins the header row to the top of the scroll container while the
	// body scrolls beneath it, so the column headers stay visible on a long table.
	// It adds the "dt-sticky" class, which the stylesheet turns into a sticky,
	// opaque thead (position:sticky; top:0). Opt-in per table.
	StickyHead bool

	// Virtual, when non-nil, renders the body as a windowed (virtualized) list: only
	// the rows near the viewport are materialized, with spacer rows preserving the full
	// scroll height, so a list of thousands of rows stays smooth. Body is ignored in
	// this mode — rows come from Virtual.RowAt. See datatable_virtual.go.
	Virtual *VirtualSpec

	// Sort state. Sort is the active SortKey; Dir is "asc" or "desc".
	Sort, Dir string
	OnSort    func(sortKey string)

	// Optional column resize callbacks. When OnResize is non-nil, every Column
	// with a non-empty Key renders a drag/keyboard resize handle on its right edge.
	OnResize     func(colKey string, widthPx int)
	OnResetWidth func(colKey string)

	// SortSpinner makes the table manage a sort-in-progress indicator itself: clicking a
	// sortable header shows a spinner on that column (and marks the table aria-busy)
	// while the re-sort runs, then clears when the new Sort/Dir arrive. The re-sort
	// (the OnSort call) is deferred one macrotask so the spinner paints first — useful
	// when sorting a large list is momentarily expensive. Opt-in; the caller passes a
	// plain OnSort and the table owns the indicator. No per-caller state machine needed.
	SortSpinner bool

	// Busy marks the table as mid-update for a reason the table does not own — a
	// debounced search still in flight, say. It has the same effect as a sort in
	// flight: aria-busy, dimmed rows, and row actions inert, because the rows on
	// screen answer a query that has already been superseded (C628). The managed
	// sort spinner ORs into this; a caller never has to coordinate the two.
	Busy bool
	// BusyLabel is what the table announces while Busy is set. Empty falls back to
	// the generic updating message.
	BusyLabel string

	// Pagination (optional — omit OnPage to render no footer). Page is 1-based;
	// Total is the full (unpaged) row count; PageSize<=0 means "all".
	Page, Total, PageSize int
	PageSizes             []int
	OnPage                func(page int)
	OnPageSize            func(size int)

	// TopPager also renders the pager (page nav + rows-per-page) ABOVE the table, not
	// only below it — so on a long list the rows-per-page control is reachable without
	// scrolling all the way to the bottom. No effect when OnPage is nil.
	TopPager bool

	// AnchorID, when set, is the id put on the <table> element and used by the pager:
	// clicking prev/next scrolls this element back to the top of its scroll container,
	// so a user who paged from the bottom lands on the top of the new page instead of
	// being stranded at the bottom. Empty (default) disables the scroll.
	AnchorID string
}

// DataTable renders the table chrome around the caller-rendered Body rows. It is a
// thin wrapper over the dataTable component so the table's own hooks (the managed
// sort spinner) stay isolated from the caller's hook order — and so the table can be
// rendered conditionally (e.g. only when there are rows) like any component.
func DataTable(props DataTableProps) ui.Node {
	return ui.CreateElement(dataTable, props)
}

// dataTable is the table component: the header row, the body (a windowed virtual list
// or the caller's rows), an optional top + bottom pager, and the managed sort spinner.
func dataTable(props DataTableProps) ui.Node {
	// Managed sort spinner (SortSpinner): clicking a sortable header shows a spinner on
	// that column while the re-sort runs, then clears when the new Sort/Dir props arrive.
	// The OnSort call is deferred one macrotask so the spinner paints before the (maybe
	// heavy) re-sort. The hooks run unconditionally so the hook order is stable; they
	// stay inert unless SortSpinner is set. This is what makes the spinner a standard
	// table config rather than a per-screen state machine.
	sorting := ui.UseState("")
	ui.UseEffect(func() func() {
		if sorting.Get() != "" {
			// C569: clear AFTER the browser has painted the re-sorted body, not in the
			// same effect pass the new Sort/Dir arrive in. Effects run before paint, and
			// a virtualized body materializes its window a frame later still — so
			// clearing inline dropped aria-busy (and the header spinner, and the dimmed
			// tbody) while the rows on screen were still in the OLD order. That gap is
			// exactly the "new sort state over old rows" the busy state exists to
			// prevent: a fast click-and-read lands in it. rAF fires before the next
			// paint, so the extra macrotask puts the clear after it.
			deferPaint(func() { sorting.Set("") })
		}
		return nil
	}, props.Sort+"|"+props.Dir)
	sortingKey := ""
	onSort := props.OnSort
	if props.SortSpinner && props.OnSort != nil {
		sortingKey = sorting.Get()
		raw := props.OnSort
		onSort = func(key string) {
			if sorting.Get() != "" {
				return // a sort is already in flight; ignore re-entrant clicks
			}
			sorting.Set(key)
			deferMacrotask(func() { raw(key) })
		}
	}

	// C626: the header is ARIA row 1, so a virtualized body's absolute row
	// positions have something to count from.
	headers := []any{Attr("aria-rowindex", "1")}
	for _, c := range props.Columns {
		headers = append(headers, ui.CreateElement(dtHeader, dtHeaderProps{
			Col: c, Sort: props.Sort, Dir: props.Dir, OnSort: onSort,
			Sorting:      sortingKey != "" && sortingKey == c.SortKey,
			OnResize:     props.OnResize,
			OnResetWidth: props.OnResetWidth,
		}))
	}
	cls := "data-table"
	if props.Class != "" {
		cls += " " + props.Class
	}
	if props.StickyHead {
		cls += " dt-sticky"
	}

	// The body is either a windowed virtual list (huge datasets) or the caller's
	// pre-rendered rows.
	var body ui.Node
	if props.Virtual != nil {
		vs := *props.Virtual
		if vs.ColSpan == 0 {
			vs.ColSpan = len(props.Columns)
		}
		body = ui.CreateElement(dtVirtualBody, vs)
	} else {
		body = Tbody(props.Body)
	}

	// The caption is the table's own voice: sr-only, a live region, and the root
	// stays a <table> so no caller's layout changes.
	//
	// C625 puts the sort state in it — the state in words, for the reader who
	// cannot see the rows dim — and announces BOTH transitions, into the busy
	// window and out of it naming the order that settled, because a "sorting…"
	// that never resolves is its own kind of stale.
	//
	// C626 puts the virtualization in it. A windowed body holds ~40 of N rows, and
	// without this the table simply lied about its own size: assistive tech was
	// told "1–3284 of 3284" by the pager and then handed a table it could count 40
	// rows in, with no way to tell that the rest exist or where the rendered ones
	// sit among them.
	tableArgs := []any{ClassStr(cls),
		Caption(css.Class(tw.SrOnly), Attr("data-testid", "dt-status"),
			Attr("role", "status"), Attr("aria-live", "polite"),
			dtCaptionText(props, sortingKey)),
	}
	if props.Virtual != nil {
		// aria-rowcount counts the header row, hence +1.
		tableArgs = append(tableArgs, Attr("aria-rowcount", strconv.Itoa(props.Virtual.Count+1)))
	}
	if props.AriaLabel != "" {
		tableArgs = append(tableArgs, Attr("aria-label", props.AriaLabel))
	}
	if props.TestID != "" {
		tableArgs = append(tableArgs, Attr("data-testid", props.TestID))
	}
	tableArgs = append(tableArgs, Thead(Tr(headers...)), body)
	if props.Foot != nil {
		tableArgs = append(tableArgs, props.Foot)
	}
	// C625/C628: one busy state, whatever put the table into it. While it is set
	// the rows on screen do not yet answer the request the rest of the UI has
	// already acted on, so they are dimmed AND made inert (the stylesheet drops
	// pointer-events) — a fast click-and-read must not be able to open the row it
	// was looking at a moment ago.
	if sortingKey != "" || props.Busy {
		tableArgs = append(tableArgs, Attr("aria-busy", "true"))
	}
	// The scroll anchor rides on the <table> element so the pager can scroll it back
	// to the top of its container on page nav (see dtPager) and the skip-to-transactions
	// link can move keyboard focus straight to the ledger table (#231). Empty AnchorID = no anchor.
	if props.AnchorID != "" {
		tableArgs = append(tableArgs, Attr("id", props.AnchorID), Attr("tabindex", "-1"))
	}
	table := Table(tableArgs...)
	if props.OnPage == nil {
		return table
	}
	// Use the app-standard Pager (range + rows-per-page + prev/next + jump-to-page). The
	// bottom pager always shows (it carries the range + rows-per-page); the TOP one mirrors it
	// only when there's more than one page, so a short list isn't topped with a dead pager.
	pager := func(top bool) ui.Node {
		return Pager(PagerProps{
			Page: props.Page, Total: props.Total, PageSize: props.PageSize,
			PageSizes: props.PageSizes, OnPage: props.OnPage, OnPageSize: props.OnPageSize,
			Top: top, AnchorID: props.AnchorID, IDPrefix: "dt",
		})
	}
	// Show the top pager when the list has more rows than the SMALLEST page size — i.e. when
	// paging/sizing is meaningful. Guarding on total (not the current page count) means
	// clicking a bigger size never makes the top pager vanish under the cursor.
	minSize := 0
	if len(props.PageSizes) > 0 {
		minSize = props.PageSizes[0]
	}
	if props.TopPager && props.Total > minSize {
		return Div(pager(true), table, pager(false))
	}
	return Div(table, pager(false))
}

// dtCaptionText is the sentence the table's sr-only caption carries: what it is
// doing right now, and — when the body is windowed — how much of itself it is
// actually rendering.
//
// The virtual half is the honest version of the count the pager shows. "1–3284 of
// 3284" is true about the MATCHES and false about the DOM, and the gap between
// those two is what made "All" unusable with a screen reader (C626): the status
// implied 3,284 tabbable rows where about 40 existed. Naming both numbers, plus
// aria-rowcount/aria-rowindex to place the rendered ones, is what lets assistive
// tech understand the set it is being shown a window into.
func dtCaptionText(props DataTableProps, sortingKey string) string {
	if sortingKey != "" {
		return uistate.T("ui.table.sorting")
	}
	if props.Busy {
		if props.BusyLabel != "" {
			return props.BusyLabel
		}
		return uistate.T("ui.table.updating")
	}
	settled := ""
	if props.Sort != "" {
		label := props.Sort
		for _, c := range props.Columns {
			if c.SortKey == props.Sort && c.Label != "" {
				label = c.Label
				break
			}
		}
		dir := uistate.T("ui.table.descending")
		if props.Dir == "asc" {
			dir = uistate.T("ui.table.ascending")
		}
		settled = uistate.T("ui.table.sortedBy", label, dir)
	}
	if props.Virtual == nil {
		return settled
	}
	window := uistate.T("ui.table.virtualCaption", textutil.Plural(props.Virtual.Count, "row"))
	if settled == "" {
		return window
	}
	return settled + " " + window
}

type dtHeaderProps struct {
	Col          Column
	Sort, Dir    string
	OnSort       func(string)
	Sorting      bool // this column is being re-sorted — show a spinner, not the caret
	OnResize     func(colKey string, widthPx int)
	OnResetWidth func(colKey string)
}

// dtHeader renders one column header — a plain <th> or a sortable header button.
func dtHeader(props dtHeaderProps) ui.Node {
	c := props.Col
	key := c.SortKey
	on := ui.UseEvent(func(e ui.Event) {
		e.PreventDefault()
		if props.OnSort != nil {
			props.OnSort(key)
		}
	})
	onClick := OnClick(on)
	args := []any{Attr("scope", "col")}
	if c.Class != "" {
		args = append(args, ClassStr(c.Class))
	}
	if c.WidthPx > 0 {
		args = append(args, Style(map[string]string{"width": strconv.Itoa(c.WidthPx) + "px"}))
	}
	var resizer ui.Node
	if c.Key != "" && props.OnResize != nil {
		resizer = ui.CreateElement(dtColResizer, dtColResizerProps{
			ColKey:   c.Key,
			Label:    c.Label,
			OnResize: props.OnResize,
			OnReset:  props.OnResetWidth,
		})
	}
	if c.SortKey == "" {
		if c.Head != nil {
			args = append(args, c.Head)
		} else {
			args = append(args, c.Label)
		}
		if resizer != nil {
			args = append(args, resizer)
		}
		return Th(args...)
	}
	ariaSort := "none"
	var caretIcon ui.Node
	if props.Sort == c.SortKey {
		if props.Dir == "asc" {
			ariaSort = "ascending"
			caretIcon = Icon(icon.ArrowUp, css.Class(tw.W4, tw.H4, tw.ShrinkO))
		} else {
			ariaSort = "descending"
			caretIcon = Icon(icon.ArrowDown, css.Class(tw.W4, tw.H4, tw.ShrinkO))
		}
	}
	// While this column's sort is in flight, swap the caret for a spinner so the user
	// sees the sort is working (the sticky header keeps it in view on a long list).
	if props.Sorting {
		caretIcon = Span(css.Class("dt-spin dt-spin-sm"), Attr("aria-hidden", "true"))
	}
	// The label has its own element. A button that holds it as bare text loses the text in the
	// browser when the caret or spinner joins it, leaving the sorted column unnamed.
	args = append(args, Attr("aria-sort", ariaSort),
		Button(css.Class("th-sort"), Type("button"), onClick, Span(css.Class("th-label"), c.Label), caretIcon))
	if resizer != nil {
		args = append(args, resizer)
	}
	return Th(args...)
}

type pagerSizeBtnProps struct {
	Size   int // the page-size value (AllPageSize for "All")
	Label  string
	Active bool
	OnPick func(int)
}

// pagerSizeBtn is one rows-per-page choice, rendered as a button so its click
// handler carries the exact value directly. This replaced a controlled <select>
// whose change handler couldn't reliably read the chosen value (the framework's
// GetValue lagged a render), so picking "All" silently kept the old size (L78-T2).
// Its own component so the click hook stays at a stable call-site (On*-in-loop rule).
func pagerSizeBtn(props pagerSizeBtnProps) ui.Node {
	onClick := ui.UseEvent(func(e ui.Event) { e.PreventDefault(); props.OnPick(props.Size) })
	cls := "btn pager-size"
	if props.Active {
		cls += " active"
	}
	args := []any{css.Class(cls), Type("button"), OnClick(onClick)}
	if props.Active {
		args = append(args, Attr("aria-pressed", "true"))
	} else {
		args = append(args, Attr("aria-pressed", "false"))
	}
	args = append(args, props.Label)
	return Button(args...)
}
