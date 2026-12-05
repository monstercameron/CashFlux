// SPDX-License-Identifier: MIT

package styles

// registerTxnCalendar emits the /transactions calendar view (TX8): the month-grid
// day cells (net figure + transaction-density dots + recurring ghost labels) and
// the prev/next month nav. It reuses the shared .cal-grid/.cal-cell/.cal-head/
// .cal-dot vocabulary from the bills calendar and layers the ledger-specific
// pieces. Token-based throughout so it tracks every theme.
func registerTxnCalendar() {
	// The loader sits over the rows and fades out, so the day's rows show beneath it at once.
	keyframes("txnCalPreviewLoaderOut",
		at("0%", prop("opacity", "1")),
		at("70%", prop("opacity", "1")),
		at("100%", prop("opacity", "0"), prop("visibility", "hidden")),
	)
	keyframes("txnCalPreviewContentIn",
		at("0%", prop("opacity", "0")),
		at("100%", prop("opacity", "1")),
	)
	rule(".txn-cal-preview-body",
		display("grid"),
		minWidth("14rem"),
	)
	rule(".txn-cal-preview-loading, .txn-cal-preview-content",
		gridArea("1 / 1"),
	)
	rule(".txn-cal-preview-loading",
		zIndex("1"),
		background("var(--bg-card)"),
		prop("animation", "txnCalPreviewLoaderOut 420ms ease-out both"),
	)
	rule(".txn-cal-preview-content",
		prop("animation", "txnCalPreviewContentIn 180ms ease-out 240ms both"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".txn-cal-preview-loading",
		display("none"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".txn-cal-preview-content",
		prop("animation", "none"),
	)
	// The day preview lists its rows in the popover. The loader sits beside its words.
	rule(".txn-cal-preview-list",
		display("grid"),
		gap("var(--space-1)"),
		minWidth("14rem"),
		maxWidth("22rem"),
	)
	rule(".txn-cal-preview-row",
		display("flex"),
		alignItems("baseline"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		fontSize("var(--font-size-md)"),
	)
	rule(".txn-cal-preview-label",
		minWidth("0"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".txn-cal-preview-amount",
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		whiteSpace("nowrap"),
	)
	rule(".txn-cal-preview-loading",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-xs)"),
	)
	rule(".txn-cal",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-3)"),
		prop("container-type", "inline-size"),
	)
	rule(".txn-cal-nav",
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("justify-content", "space-between"),
		prop("gap", "var(--space-2)"),
	)
	rule(".txn-cal-scroll-hint",
		prop("display", "none"),
		prop("color", "var(--muted)"),
		prop("font-size", "var(--font-size-xs)"),
		prop("text-align", "right"),
	)
	rawBlock(`@container (max-width: 960px){.txn-cal-scroll-hint{display:inline}}`)
	rule(".txn-cal-month",
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("font-size", "var(--font-size-md)"),
		prop("min-width", "10rem"),
		prop("text-align", "center"),
	)
	rule(".txn-cal-viewport",
		prop("max-width", "100%"),
		prop("overflow-x", "auto"),
		prop("overscroll-behavior-inline", "contain"),
		prop("scrollbar-width", "thin"),
		prop("scrollbar-color", "var(--border) transparent"),
	)
	rule(".txn-cal-weeks",
		prop("display", "grid"),
		prop("grid-template-columns", "repeat(8,minmax(7rem,1fr))"),
		prop("min-width", "56rem"),
		prop("gap", "var(--space-1)"),
	)
	// Each row owns its own 8-column grid track rather than display:contents so
	// role="row" stays present in the accessibility tree for role="columnheader"
	// and role="gridcell" children (#114).
	rule(".txn-cal-week-head, .txn-cal-week-row",
		prop("display", "grid"),
		prop("grid-template-columns", "repeat(8,minmax(7rem,1fr))"),
		prop("grid-column", "1 / -1"),
		prop("gap", "var(--space-1)"),
	)
	rule(".txn-cal-gridcell",
		prop("display", "flex"),
		prop("position", "relative"),
		prop("min-width", "0"),
	)
	rule(".txn-cal-gridcell > .txn-cal-cell",
		prop("width", "100%"),
	)
	rule(".txn-cal-day-preview-btn",
		prop("position", "absolute"),
		prop("top", "var(--space-1)"),
		prop("right", "var(--space-1)"),
		prop("min-width", "24px"),
		prop("min-height", "24px"),
		prop("padding", "0 var(--space-1)"),
		prop("border", "var(--border-hairline)"),
		prop("border-radius", "var(--radius-sm)"),
		prop("background", "var(--bg-elev)"),
		prop("color", "var(--text-dim)"),
		prop("font-size", "var(--font-size-xs)"),
		prop("cursor", "pointer"),
	)
	rule(".txn-cal-preview-actions",
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("justify-content", "flex-end"),
		prop("gap", "var(--space-2)"),
		prop("margin-top", "var(--space-3)"),
		prop("padding-top", "var(--space-2)"),
		prop("border-top", "var(--border-hairline)"),
	)
	rule(".txn-cal-week-head",
		prop("margin-top", "var(--space-2)"),
	)
	rule(".txn-cal-week-head .cal-head",
		prop("font-size", "var(--font-size-xs)"),
		prop("font-weight", "var(--font-weight-medium)"),
		prop("color", "var(--muted)"),
		prop("text-transform", "none"),
	)
	rule(".txn-cal-week-total",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("justify-content", "center"),
		prop("gap", "var(--space-1)"),
		prop("box-sizing", "border-box"),
		prop("min-width", "0"),
		prop("height", "8rem"),
		prop("overflow", "hidden"),
		prop("padding", "var(--space-2) var(--space-2)"),
		prop("border", "var(--border-hairline)"),
		prop("border-radius", "var(--radius-lg)"),
		prop("background", "var(--bg-card)"),
	)
	rule(".txn-cal-week-spent, .txn-cal-week-income, .txn-cal-week-count",
		prop("font-size", "var(--font-size-md)"),
		prop("font-variant-numeric", "tabular-nums"),
		prop("overflow", "hidden"),
		prop("text-overflow", "ellipsis"),
		prop("white-space", "nowrap"),
	)
	rule(".txn-cal-week-count",
		prop("font-size", "var(--font-size-xs)"),
		prop("font-weight", "var(--font-weight-medium)"),
		prop("color", "var(--muted)"),
	)
	rule(".txn-cal-week-spent",
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("white-space", "nowrap"),
	)
	rule(".txn-cal-week-income",
		prop("font-weight", "var(--font-weight-medium)"),
	)
	// Day cells are buttons: reset the button chrome so they read as calendar cells,
	// keep them keyboard-focusable, and give a clear focus ring.
	rule(".txn-cal-cell",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("align-items", "stretch"),
		prop("gap", "var(--space-1)"),
		prop("box-sizing", "border-box"),
		prop("min-width", "0"),
		prop("height", "8rem"),
		prop("overflow", "hidden"),
		prop("padding", "var(--space-2) var(--space-2)"),
		prop("border", "var(--border-hairline)"),
		prop("border-radius", "var(--radius-lg)"),
		prop("background", "var(--bg-card)"),
		prop("text-align", "left"),
		prop("cursor", "pointer"),
		prop("transition", "background var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".txn-cal-cell:hover:not(:disabled)",
		prop("border-color", "color-mix(in srgb, var(--accent) 45%, var(--border))"),
		prop("background", "color-mix(in srgb, var(--accent) 8%, var(--bg-card))"),
	)
	rule(".txn-cal-cell:focus-visible",
		prop("outline", "2px solid var(--accent)"),
		prop("outline-offset", "-2px"),
	)
	rule(".txn-cal-cell.out",
		prop("opacity", "0.4"),
		prop("cursor", "pointer"),
		prop("background", "transparent"),
	)
	rule(".txn-cal-cell.today",
		prop("border-color", "var(--accent)"),
		prop("outline", "2px solid var(--accent)"),
		prop("outline-offset", "-2px"),
		prop("background", "var(--bg-card)"),
		prop("box-shadow", "none"),
	)
	rule(".txn-cal-legend",
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-2)"),
	)
	rule(".txn-cal-legend-dots",
		prop("display", "inline-flex"),
		prop("align-items", "center"),
	)
	rule(".txn-cal-legend-dot",
		prop("position", "static"),
		prop("width", "7px"),
		prop("height", "7px"),
		prop("border-radius", "var(--radius-pill)"),
		prop("background", "var(--accent)"),
	)
	rule(".txn-cal-net",
		prop("font-size", "var(--font-size-md)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("font-variant-numeric", "tabular-nums"),
		prop("overflow", "hidden"),
		prop("text-overflow", "ellipsis"),
		prop("white-space", "nowrap"),
	)
	// One line per figure keeps every day cell the same height, whatever its amounts say.
	rule(".txn-cal-moved, .txn-cal-week-moved",
		prop("overflow", "hidden"),
		prop("text-overflow", "ellipsis"),
		prop("white-space", "nowrap"),
	)
	// The day preview is an interactive popover with Open day in ledger and Close
	// buttons; it must receive pointer events so clicks do not fall through to
	// underlying calendar cells (#268).
	rule(".cf-overlay__surface:has([data-testid=\"txn-cal-preview\"])",
		prop("pointer-events", "auto"),
	)
	rule(".txn-cal-net.text-down",
		prop("color", "var(--money-negative)"),
	)
	rule(".txn-cal-dots",
		prop("display", "flex"),
		prop("flex-wrap", "wrap"),
		prop("gap", "var(--space-1)"),
		prop("margin-top", "auto"),
	)
	rule(".txn-cal-dots .cal-dot",
		prop("width", "5px"),
		prop("height", "5px"),
		prop("border-radius", "var(--radius-pill)"),
		prop("background", "color-mix(in srgb, var(--accent) 70%, var(--border))"),
	)
	// Ghost: a dimmed recurring label projected onto its due date; no interaction.
	rule(".txn-cal-ghost",
		prop("display", "block"),
		prop("font-size", "var(--font-size-xs)"),
		prop("font-weight", "var(--font-weight-medium)"),
		prop("line-height", "1.25"),
		prop("overflow", "hidden"),
		prop("text-overflow", "ellipsis"),
		prop("white-space", "nowrap"),
		prop("border-left", "2px dashed color-mix(in srgb, var(--accent) 55%, var(--border))"),
		prop("padding-left", "var(--space-1)"),
	)
	rule(".txn-cal-ghost-status, .txn-cal-ghost-label",
		prop("display", "block"),
		prop("overflow", "hidden"),
		prop("text-overflow", "ellipsis"),
		prop("white-space", "nowrap"),
	)
	rule(".txn-cal-ghost-missed",
		prop("white-space", "nowrap"),
		prop("overflow", "hidden"),
		prop("text-overflow", "ellipsis"),
	)
	rule(".txn-cal-more-due",
		prop("display", "block"),
		prop("font-size", "var(--font-size-xs)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("color", "color-mix(in srgb, var(--accent) 78%, var(--text))"),
		prop("overflow", "hidden"),
		prop("text-overflow", "ellipsis"),
		prop("white-space", "nowrap"),
	)
	rule(".txn-cal-overflow",
		prop("border-top", "var(--border-hairline)"),
		prop("padding-top", "var(--space-2)"),
		prop("font-size", "var(--font-size-xs)"),
	)
	rule(".txn-cal-overflow summary",
		prop("width", "fit-content"),
		prop("cursor", "pointer"),
		prop("color", "var(--accent)"),
		prop("font-weight", "var(--font-weight-semibold)"),
	)
	rule(".txn-cal-overflow summary:focus-visible",
		prop("outline", "2px solid var(--accent)"),
		prop("outline-offset", "2px"),
	)
	rule(".txn-cal-overflow-list",
		prop("display", "grid"),
		prop("gap", "var(--space-2)"),
		prop("padding", "var(--space-3) 0 var(--space-1)"),
	)
	rule(".txn-cal-overflow-day",
		prop("display", "flex"),
		prop("gap", "var(--space-3)"),
	)
	rule(".txn-cal-overflow-date",
		prop("min-width", "3.5rem"),
		prop("color", "var(--muted)"),
	)
	rule(".txn-cal-overflow-items",
		prop("display", "grid"),
		prop("gap", "var(--space-2)"),
	)
	rule(".txn-cal-overflow-item",
		prop("display", "flex"),
		prop("flex-wrap", "wrap"),
		prop("gap", "var(--space-1) var(--space-2)"),
	)
	rule(".txn-cal-ghost-missed",
		prop("color", "var(--warn, #d97706)"),
		prop("border-left-color", "var(--warn, #d97706)"),
	)
}
