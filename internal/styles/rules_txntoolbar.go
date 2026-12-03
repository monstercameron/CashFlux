// SPDX-License-Identifier: MIT

package styles

// registerTxnToolbar emits the sleek transactions-toolbar icon buttons: fixed-size glyph
// buttons (.tbar-btn) that read as an even row, each revealing its text label on hover /
// focus via a small styled tooltip (.tbar-tip) instead of carrying an inline, uneven-
// width text label.
func registerTxnToolbar() {
	rule(".tbar-btn",
		position("relative"),
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		width("2.25rem"),
		height("2.25rem"),
		padding("0"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-card)"),
		color("var(--text)"),
		cursor("pointer"),
		transition("background var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".tbar-btn:hover",
		background("var(--hover)"),
		borderColor("var(--text-dim)"),
	)
	rule(".tbar-btn:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)
	// Primary variant — the "Add" action carries the accent so the main action still
	// stands out at a glance.
	rule(".tbar-btn.primary",
		background("var(--accent)"),
		borderColor("var(--accent)"),
		color("#fff"),
	)
	rule(".tbar-btn.primary:hover",
		background("#276f47"),
		borderColor("#276f47"),
	)
	// Danger variant — destructive actions (e.g. bulk delete).
	rule(".tbar-btn.danger",
		color("var(--danger)"),
	)
	rule(".tbar-btn.danger:hover",
		background("rgba(216,113,111,0.12)"),
		borderColor("var(--danger)"),
	)
	// Open state — a glyph button whose flip modal / panel is currently open stays
	// highlighted (accent tint) until it's dismissed, so the trigger reads as active.
	rule(".tbar-btn.open",
		background("var(--accent-dim)"),
		borderColor("var(--accent)"),
		color("var(--accent)"),
	)
	// Stale variant — a bulk "catch-up" action (e.g. Mark all updated), tinted amber
	// like the row's stale affordance so it reads as an attention action.
	rule(".tbar-btn.stale",
		borderColor("#c2870b"),
		color("#d98c00"),
	)
	rule(".tbar-btn.stale:hover",
		background("rgba(245,158,11,0.12)"),
		borderColor("#d98c00"),
	)

	// Behavior badge — a small corner mark tells you what a toolbar action DOES before
	// you click it: an overlapping-windows glyph for buttons that open a flip modal
	// (⧉), an up-right arrow for buttons that navigate to another page (↗). It's
	// persistent (not hover-only) so the toolbar stays scannable; the hover tooltip then
	// spells it out in words.
	rule(".tbar-btn.opens-modal::after, .tbar-btn.opens-page::after",
		position("absolute"),
		bottom("-3px"),
		right("-3px"),
		width("0.9rem"),
		height("0.9rem"),
		borderRadius("var(--radius-sm)"),
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		fontSize("var(--font-size-xs)"),
		lineHeight("1"),
		fontWeight("var(--font-weight-semibold)"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		color("var(--text-dim)"),
		pointerEvents("none"),
	)
	rule(".tbar-btn.opens-modal::after",
		content("\"⧉\""),
	)
	rule(".tbar-btn.opens-page::after",
		content("\"↗\""),
	)
	// The badge takes on the button's emphasis on hover so it reads as one control.
	rule(".tbar-btn.opens-modal:hover::after",
		borderColor("var(--accent)"),
		color("var(--accent)"),
	)
	rule(".tbar-btn.opens-page:hover::after",
		borderColor("var(--text)"),
		color("var(--text)"),
	)

	// Hover/focus tooltip revealing the action's label below the glyph. A flex column so
	// a button that opens a modal / navigates can add a dim second line naming that
	// behavior under the label.
	rule(".tbar-tip",
		position("absolute"),
		top("calc(100% + 6px)"),
		left("50%"),
		transform("translateX(-50%) translateY(-2px)"),
		display("flex"),
		flexDirection("column"),
		alignItems("center"),
		rowGap("var(--space-1)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-md)"),
		background("var(--bg-elev)"),
		color("var(--text)"),
		border("var(--border-hairline)"),
		fontSize("var(--font-size-xs)"),
		whiteSpace("nowrap"),
		pointerEvents("none"),
		opacity("0"),
		transition("opacity var(--motion-fast) var(--ease-standard), transform var(--motion-fast) var(--ease-standard)"),
		zIndex("var(--z-popover)"),
		boxShadow("0 4px 12px rgba(0,0,0,.25)"),
	)
	// Second line: a dim "Opens a dialog" / "Opens a page" hint that echoes the corner
	// badge in words, so the modal-vs-navigation distinction is unmistakable on hover.
	rule(".tbar-tip-kind",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".tbar-btn:hover .tbar-tip, .tbar-btn:focus-visible .tbar-tip",
		opacity("1"),
		transform("translateX(-50%) translateY(0)"),
	)
	// The right-most toolbar action sits at the edge of the content column, so a
	// center-anchored tooltip would spill past the viewport. Anchor the last action's
	// tooltip to its own right edge instead so it always stays fully on-screen.
	rule(".filter-toolbar > .tbar-btn:last-child .tbar-tip",
		left("auto"),
		right("0"),
		transform("translateY(-2px)"),
	)
	rule(".filter-toolbar > .tbar-btn:last-child:hover .tbar-tip, .filter-toolbar > .tbar-btn:last-child:focus-visible .tbar-tip",
		transform("translateY(0)"),
	)

	// Filters glyph trigger: the active-filter count as a corner badge, and an accent
	// tint on the glyph when any filter is active.
	rule(".tbar-btn.filters-trigger .filter-badge",
		position("absolute"),
		top("-5px"),
		right("-5px"),
		minWidth("1rem"),
		height("1rem"),
		padding("0 var(--space-1)"),
		borderRadius("var(--radius-pill)"),
		background("var(--accent)"),
		color("#fff"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1"),
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
	)
	rule(".tbar-btn.filters-trigger.active",
		borderColor("var(--accent)"),
		color("var(--accent)"),
	)

	// Bulk-action bar: one compact flat row. The category/member selects are capped
	// narrow so the whole row fits without needing to scroll — and crucially WITHOUT an
	// overflow clip, which would cut off the glyph buttons' hover tooltips (they sit
	// just below each button).
	// Bulk-action bar: the app's standard toolbar buttons (.btn/.btn-tool) + standard
	// .field selects, wrapping to a second row on narrow widths rather than scrolling or
	// stacking. Nothing here overrides the shared button styling.
	rule(".bulk-bar",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		padding("var(--space-1) 0"),
	)
	rule(".bulk-count",
		flexShrink("0"),
		whiteSpace("nowrap"),
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text-dim)"),
	)
	rule(".bulk-bar select, .bulk-bar .field",
		maxWidth("190px"),
		minWidth("0"),
	)

	// Tooltip stacking: a ledger tile establishes a transform stacking context on hover
	// (the lift), which would otherwise trap a .tbar-tip below the tile beneath it. Lift
	// the hovered tile's layer above its siblings so the tooltip paints on top.
	rule(".bento-ledger > .w:hover",
		position("relative"),
		zIndex("5"),
	)
	// General glyph-tooltip stacking: ANY toolbar tile (accounts, budgets, subscriptions —
	// every FilterToolbar surface) gets the same hover transform, so its glyph tooltips
	// would be covered by the tile below. Lift a tile whenever one of its .tbar-btn glyphs
	// is hovered/focused (so its .tbar-tip is showing) above the raised-tile level (30, the
	// open-menu lift), so the tooltip always paints on top.
	rule(".bento > .w:has(.tbar-btn:hover), .bento > .w:has(.tbar-btn:focus-visible)",
		position("relative"),
		zIndex("var(--z-lift)"),
	)

	// Redesigned filter panel: each categorical dimension is a labelled group of toggle
	// pills (multi-select), then the date/amount ranges.
	rule(".filter-panel",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-5)"),
		border("1px solid var(--control-border)"),
		borderRadius("var(--radius-md)"),
		padding("var(--space-4)"),
	)
	rule(".filter-groups",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
	)
	rule(".filter-group",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".filter-group-head",
		display("flex"),
		alignItems("baseline"),
		gap("var(--space-2)"),
	)
	rule(".filter-group-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.05em"),
		textTransform("uppercase"),
		color("var(--text-dim)"),
	)
	// "· N selected" badge next to a collapsed group's label so an active filter stays visible.
	rule(".filter-group-selcount",
		fontSize("var(--font-size-xs)"),
		color("var(--accent)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".filter-pills",
		display("flex"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		maxHeight("8.5rem"),
		overflowY("auto"),
	)
	// The "Show all N / Show less" disclosure pill for large, collapsed filter groups —
	// a quiet dashed chip that sits inline with the pills.
	rule(".filter-group-disc",
		appearance("none"),
		fontFamily("inherit"),
		cursor("pointer"),
		padding("var(--space-1) var(--space-3)"),
		borderRadius("var(--radius-pill)"),
		border("1px dashed var(--control-border)"),
		background("transparent"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-xs)"),
		whiteSpace("nowrap"),
	)
	rule(".filter-group-disc:hover",
		color("var(--accent)"),
		borderColor("var(--accent)"),
	)
	rule(".filter-pill",
		padding("var(--space-1) var(--space-3)"),
		borderRadius("var(--radius-pill)"),
		border("1px solid var(--control-border)"),
		background("var(--bg-card)"),
		color("var(--text)"),
		fontSize("var(--font-size-md)"),
		cursor("pointer"),
		whiteSpace("nowrap"),
		transition("background var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".filter-pill:hover",
		borderColor("var(--text-dim)"),
	)
	rule(".filter-pill.on",
		background("var(--accent)"),
		borderColor("var(--accent)"),
		color("#fff"),
	)
	rule(".filter-pill:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)
	rule(".filter-ranges",
		display("flex"),
		flexWrap("wrap"),
		gap("var(--space-3)"),
		alignItems("flex-end"),
	)
	rule(".txn-count-range",
		marginLeft("auto"),
		whiteSpace("nowrap"),
		fontVariantNumeric("tabular-nums"),
		color("var(--text-dim)"),
	)

	// The bulk bar floats over the ledger on one non-wrapping row. The compound selector
	// wins over the plain .bulk-bar wrap and padding above.
	rule(".bulk-bar.txn-bulkbar-overlay",
		boxSizing("border-box"),
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		minHeight("48px"),
		padding("0 var(--space-4)"),
		flexWrap("nowrap"),
		whiteSpace("nowrap"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
	)
	// On a phone the bar spans the screen above the bottom tab bar and wraps its actions.
	// The compound selector beats the desktop left and width offsets.
	ruleMedia("(max-width: 719px)", ".bulk-bar.txn-bulkbar-overlay",
		prop("left", "12px"),
		prop("right", "12px"),
		prop("bottom", "76px"),
		prop("width", "auto"),
		prop("max-width", "none"),
		flexWrap("wrap"),
		whiteSpace("normal"),
	)
	// A filter range error takes a full row beneath the range fields.
	rule(".filter-ranges > .callout",
		flex("1 1 100%"),
	)
	// The "Add this as ..." line under the search box.
	rule(".txn-interpret-row",
		padding("var(--space-2) var(--space-1) var(--space-1)"),
	)
	// One checkbox row in the columns menu.
	rule(".txn-col-toggle-row",
		padding("var(--space-2) 0"),
		cursor("pointer"),
	)
	rule(".muted.txn-cols-hint",
		margin("0 0 var(--space-2)"),
	)
}
