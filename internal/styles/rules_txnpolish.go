// SPDX-License-Identifier: MIT

package styles

// registerTxnPolish delivers the glanceable, high-usability Transactions
// redesign aligned with the Accounts, Budgets, Goals, To-do, Reports, and
// Settings design system:
//   - Shared two-gap spacing standard (var(--gap-panel) = 16px between top-level
//     panels, var(--gap-item) = 10px between sibling cards/KPIs/items);
//   - Zero double-boxing on .bento-ledger;
//   - Tokenized Status Hero (.txn-hero) with left semantic accent bar, tone pill,
//     3-4 interactive KPI cards with tabular numerals, and clean category mix bar;
//   - Unified Command Toolbar (.txn-toolbar-card) with sliding uiw.TabStrip
//     for Ledger / Calendar switching;
//   - Breathable Ledger Table & Rows (.txn-table-card, .txn-desc-stack) giving
//     descriptions full reading room while placing account + tags cleanly below;
//   - Sticky/elevated Bulk Action Bar (.txn-bulk-bar);
//   - Refined, token-styled Transaction Modals (Add, Edit, Split, Columns,
//     History, Link, Smart Categorize, Receipt Preview).
//
// 100% canonical theme tokens — zero hardcoded hex colors.
func registerTxnPolish() {
	const (
		serif    = fontSerif
		hair     = "1px solid color-mix(in srgb, var(--border) 68%, transparent)"
		track    = "color-mix(in srgb, var(--text) 10%, transparent)"
		gapPanel = "var(--gap-panel)"
		gapItem  = "var(--gap-item)"
	)

	// --- Canvas Rhythm & Zero Double-Boxing -------------------------------------
	rule(".bento.bento-ledger, .bento-ledger",
		display("flex"),
		flexDirection("column"),
		gap(gapPanel),
	)
	rule(".bento-ledger .card",
		margin("0"),
	)
	rule(".bento-ledger > .w, .bento.bento-ledger > .w",
		padding("0"),
		border("none"),
		background("transparent"),
		boxShadow("none"),
	)
	rule(".bento-ledger > .w > .wbody",
		padding("0"),
	)
	rule(".bento-ledger .txn-surface-stack",
		display("flex"),
		flexDirection("column"),
		gap(gapPanel),
	)

	// --- Glanceable Transactions Status Hero (.txn-hero) ------------------------
	rule(".txn-hero",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
		padding("1.15rem 1.35rem"),
		borderRadius("var(--radius-xl)"),
		border("1px solid var(--border)"),
		background("var(--bg-card)"),
		boxShadow("inset 4px 0 0 var(--accent)"),
		transition("var(--card-transition)"),
	)
	rule(".txn-hero.txn-hero-positive",
		boxShadow("inset 4px 0 0 var(--up)"),
		background("linear-gradient(135deg, color-mix(in srgb, var(--up) 7%, var(--bg-card)), var(--bg-card) 58%)"),
	)
	rule(".txn-hero.txn-hero-attention",
		boxShadow("inset 4px 0 0 var(--warn)"),
		background("linear-gradient(135deg, color-mix(in srgb, var(--warn) 6%, var(--bg-card)), var(--bg-card) 58%)"),
	)
	rule(".txn-hero.txn-hero-negative",
		boxShadow("inset 4px 0 0 var(--danger)"),
		background("linear-gradient(135deg, color-mix(in srgb, var(--danger) 7%, var(--bg-card)), var(--bg-card) 58%)"),
	)
	rule(".txn-hero.txn-hero-neutral",
		boxShadow("inset 4px 0 0 var(--border)"),
	)

	rule(".txn-hero-top",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("0.5rem 1rem"),
		flexWrap("wrap"),
	)
	rule(".txn-hero-top-left",
		display("inline-flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("0.55rem 0.75rem"),
	)
	rule(".txn-hero-eyebrow",
		margin("0"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.09em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
	)
	rule(".txn-hero-pill",
		display("inline-flex"),
		alignItems("center"),
		gap("0.35rem"),
		padding("0.18rem 0.6rem"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		border(hair),
		background("var(--bg-elev)"),
		color("var(--text-dim)"),
	)
	rule(".txn-hero-pill.is-positive",
		color("var(--up)"),
		borderColor("color-mix(in srgb, var(--up) 35%, transparent)"),
		background("color-mix(in srgb, var(--up) 10%, var(--bg-card))"),
	)
	rule(".txn-hero-pill.is-negative",
		color("var(--danger)"),
		borderColor("color-mix(in srgb, var(--danger) 35%, transparent)"),
		background("color-mix(in srgb, var(--danger) 10%, var(--bg-card))"),
	)
	rule(".txn-hero-pill.is-attention",
		color("var(--warn)"),
		borderColor("color-mix(in srgb, var(--warn) 38%, transparent)"),
		background("color-mix(in srgb, var(--warn) 10%, var(--bg-card))"),
	)

	rule(".txn-hero-actions",
		display("inline-flex"),
		alignItems("center"),
		gap("0.5rem"),
		marginLeft("auto"),
		flexWrap("wrap"),
	)
	rule(".txn-hero-headline",
		display("flex"),
		alignItems("baseline"),
		flexWrap("wrap"),
		gap("0.45rem 0.75rem"),
	)
	rule(".txn-hero-figure",
		fontFamily(serif),
		fontSize("var(--font-size-hero)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1.1"),
		fontVariantNumeric("tabular-nums"),
		color("var(--text)"),
	)
	rule(".txn-hero-figure.is-positive",
		color("var(--up)"),
	)
	rule(".txn-hero-figure.is-negative",
		color("var(--danger)"),
	)
	rule(".txn-hero-period",
		fontSize("var(--font-size-md)"),
		color("var(--text-dim)"),
	)

	// --- Hero KPI Strip (.txn-hero-kpis) ----------------------------------------
	rule(".txn-hero-kpis",
		display("grid"),
		gridTemplateColumns("repeat(auto-fit, minmax(150px, 1fr))"),
		gap(gapItem),
	)
	rule(".txn-kpi-card",
		display("flex"),
		flexDirection("column"),
		gap("0.2rem"),
		padding("0.7rem 0.85rem"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("color-mix(in srgb, var(--bg-elev) 72%, var(--bg-card))"),
		textAlign("left"),
		transition("border-color 0.16s ease, background 0.16s ease, transform 0.16s ease"),
	)
	rule("button.txn-kpi-card",
		cursor("pointer"),
		width("100%"),
		fontFamily("inherit"),
	)
	rule("button.txn-kpi-card:hover",
		borderColor("color-mix(in srgb, var(--accent) 45%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 6%, var(--bg-elev))"),
	)
	rule("button.txn-kpi-card:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)
	rule(".txn-kpi-card.is-active",
		borderColor("var(--accent)"),
		background("color-mix(in srgb, var(--accent) 12%, var(--bg-elev))"),
		boxShadow("inset 0 0 0 1px color-mix(in srgb, var(--accent) 30%, transparent)"),
	)
	rule(".txn-kpi-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.04em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
	)
	rule(".txn-kpi-val",
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		lineHeight("1.2"),
		color("var(--text)"),
	)
	rule(".txn-kpi-val.is-spent",
		color("var(--danger)"),
	)
	rule(".txn-kpi-val.is-income",
		color("var(--up)"),
	)
	rule(".txn-kpi-val.is-positive",
		color("var(--up)"),
	)
	rule(".txn-kpi-val.is-negative",
		color("var(--danger)"),
	)
	rule(".txn-kpi-sub",
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
		lineHeight("1.3"),
	)

	// --- Spending Mix Bar inside Hero -------------------------------------------
	rule(".txn-hero .txn-catbar-wrap, .txn-hero .txn-count-catbar",
		marginTop("0.15rem"),
		paddingTop("0.65rem"),
		borderTop(hair),
	)
	rule(".txn-hero .txn-catbar-track",
		height("8px"),
		borderRadius("var(--radius-pill)"),
		background(track),
		overflow("hidden"),
	)

	// --- Unified Command Toolbar (.txn-toolbar-card) ----------------------------
	rule(".bento-ledger .txn-toolbar-shell, .bento-ledger .txn-toolbar-card",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
		padding("0.9rem 1.05rem"),
		borderRadius("var(--radius-xl)"),
		border("1px solid var(--border)"),
		background("var(--bg-card)"),
	)
	rule(".bento-ledger .txn-toolbar-controls",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap(gapItem),
	)
	rule(".bento-ledger .txn-toolbar-search",
		flex("1 1 260px"),
		minWidth("0"),
	)
	rule(".bento-ledger .txn-toolbar-context",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap(gapItem),
		width("100%"),
	)
	// Stabilize the month/period selector width so stepping < / > across short
	// ("May 2025") and long ("September 2026") labels never shifts the buttons
	// out from under the pointer. Scoped to beat .txn-scopebar select.txn-period-select.field.
	rule(".bento-ledger .txn-period-control",
		flex("0 0 auto"),
	)
	rule(".bento-ledger .txn-scopebar select.txn-period-select.field",
		width("11.75rem"),
		minWidth("11.75rem"),
		maxWidth("11.75rem"),
		flex("0 0 11.75rem"),
		boxSizing("border-box"),
		fontVariantNumeric("tabular-nums"),
		textOverflow("ellipsis"),
	)
	rule(".bento-ledger .txn-view-strip",
		marginLeft("auto"),
	)
	rule(".bento-ledger .txn-chips-row",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("0.4rem"),
		paddingTop("0.45rem"),
		borderTop(hair),
	)

	// --- Sticky / Elevated Bulk Action Bar (.txn-bulk-bar) ----------------------
	rule(".bento-ledger .txn-bulkbar-card, .bento-ledger .txn-bulk-bar",
		position("sticky"),
		top("0.5rem"),
		zIndex("18"),
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap(gapItem),
		padding("0.7rem 1rem"),
		borderRadius("var(--radius-lg)"),
		border("1px solid color-mix(in srgb, var(--accent) 45%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 10%, var(--bg-card))"),
		boxShadow("0 6px 20px color-mix(in srgb, var(--bg) 45%, transparent)"),
	)

	// --- Breathable Ledger Table & Rows -----------------------------------------
	rule(".bento-ledger .txn-table-card",
		borderRadius("var(--radius-xl)"),
		border("1px solid var(--border)"),
		background("var(--bg-card)"),
		overflow("visible"),
	)
	rule(".bento-ledger .txn-table-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap("0.4rem 0.9rem"),
		padding("0.9rem 1.15rem 0.65rem"),
		borderBottom(hair),
	)
	rule(".bento-ledger .txn-table",
		width("100%"),
		borderCollapse("collapse"),
	)
	rule(".bento-ledger .txn-table thead th",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.04em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
		padding("0.55rem 0.65rem"),
		borderBottom(hair),
		background("color-mix(in srgb, var(--bg-elev) 45%, var(--bg-card))"),
	)
	rule(".bento-ledger .txn-table tbody tr",
		borderBottom(hair),
		transition("background 0.12s ease"),
	)
	rule(".bento-ledger .txn-table tbody tr:hover",
		background("color-mix(in srgb, var(--accent) 5%, var(--bg-card))"),
	)
	rule(".bento-ledger .txn-table tbody tr.is-selected",
		background("color-mix(in srgb, var(--accent) 10%, var(--bg-card))"),
	)
	// Give Description generous breathing room by stacking account & tags neatly
	// on a quiet second line instead of clipping mid-tag on one cramped line,
	// while pinning the status glyphs to a clean vertical rail on the right.
	rule(".bento-ledger .txn-desc-cell",
		minWidth("0"),
	)
	rule(".bento-ledger .txn-desc-mainline",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("0.6rem"),
		width("100%"),
		minWidth("0"),
	)
	rule(".bento-ledger .txn-desc-stack",
		display("flex"),
		flexDirection("column"),
		gap("0.16rem"),
		flex("1 1 auto"),
		minWidth("0"),
	)
	rule(".bento-ledger .txn-desc-primary",
		display("flex"),
		alignItems("center"),
		gap("0.35rem"),
		minWidth("0"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text)"),
	)
	rule(".bento-ledger .txn-desc-meta",
		display("flex"),
		alignItems("center"),
		flexWrap("nowrap"),
		gap("0.35rem"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		minWidth("0"),
		overflow("hidden"),
	)
	rule(".bento-ledger .txn-desc-meta .txn-desc-account",
		flex("0 1 auto"),
		minWidth("0"),
		whiteSpace("nowrap"),
		overflow("hidden"),
		textOverflow("ellipsis"),
	)
	rule(".bento-ledger .txn-desc-meta .txn-desc-tags",
		display("inline-flex"),
		alignItems("center"),
		gap("0.25rem"),
		flex("0 0 auto"),
	)
	rule(".bento-ledger .txn-desc-status",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("flex-end"),
		gap("0.3rem"),
		flex("0 0 auto"),
		marginLeft("auto"),
	)
	rule(".bento-ledger .txn-tag-pill",
		display("inline-flex"),
		alignItems("center"),
		padding("0.06rem 0.42rem"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		border(hair),
		background("var(--bg-elev)"),
		color("var(--text-dim)"),
		whiteSpace("nowrap"),
	)
	rule(".bento-ledger .txn-tag-pill:hover",
		borderColor("color-mix(in srgb, var(--accent) 45%, var(--border))"),
		color("var(--text)"),
	)
	rule(".bento-ledger .txn-amount-cell",
		fontVariantNumeric("tabular-nums"),
		fontWeight("var(--font-weight-semibold)"),
		whiteSpace("nowrap"),
	)

	// --- Refined Calendar Surface -----------------------------------------------
	rule(".bento-ledger .txn-cal-card",
		borderRadius("var(--radius-xl)"),
		border("1px solid var(--border)"),
		background("var(--bg-card)"),
		padding("1rem 1.15rem"),
	)

	// --- Refined Transaction Modals (Add, Edit, Split, Columns, History, Link) --
	rule(".txn-edit-panel, .txn-split-panel, .txn-cols-panel, .txn-history-panel, .txn-link-panel, .txn-smartcat-panel",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
	)
	// Give the Add/Edit form summary banner, direction toggle, and category picker
	// crisp edge-to-edge alignment with zero awkward single-button wrapping.
	rule(".txn-form-record",
		width("100%"),
		padding("0.75rem 0.9rem"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("color-mix(in srgb, var(--bg-elev) 70%, var(--bg-card))"),
	)
	rule(".txn-form .txn-dir-toggle",
		display("grid"),
		gridTemplateColumns("repeat(3, minmax(0, 1fr))"),
		gap("0.35rem"),
		width("100%"),
	)
	rule(".txn-form .txn-dir-option",
		width("100%"),
		justifyContent("center"),
		whiteSpace("nowrap"),
	)
	rule(".txn-form .txn-cat-row",
		width("100%"),
	)
	rule(".txn-form .cf-field select, .txn-form .cf-field input, .txn-form .cf-field textarea",
		width("100%"),
	)
	rule(".txn-form .txn-form-details",
		padding("0.75rem 0.9rem"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("color-mix(in srgb, var(--bg-elev) 45%, var(--bg-card))"),
	)
	rule(".txn-modal-sec-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("0.5rem"),
		paddingBottom("0.35rem"),
		marginBottom("0.35rem"),
		borderBottom(hair),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.08em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
	)
	rule(".txn-modal-card",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
		padding("0.85rem 1rem"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("color-mix(in srgb, var(--bg-elev) 65%, var(--bg-card))"),
	)
	rule(".txn-split-meter",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("0.6rem"),
		padding("0.6rem 0.85rem"),
		borderRadius("var(--radius-md)"),
		border(hair),
		background("var(--bg-elev)"),
		fontSize("var(--font-size-sm)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".txn-split-meter.is-balanced",
		borderColor("color-mix(in srgb, var(--up) 45%, transparent)"),
		background("color-mix(in srgb, var(--up) 10%, var(--bg-elev))"),
		color("var(--up)"),
	)
	rule(".txn-split-meter.is-over",
		borderColor("color-mix(in srgb, var(--danger) 45%, transparent)"),
		background("color-mix(in srgb, var(--danger) 10%, var(--bg-elev))"),
		color("var(--danger)"),
	)
	rule(".txn-cols-list",
		display("flex"),
		flexDirection("column"),
		gap("0.45rem"),
	)
	rule(".txn-cols-item",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("0.75rem"),
		padding("0.55rem 0.75rem"),
		borderRadius("var(--radius-md)"),
		border(hair),
		background("var(--bg-elev)"),
	)
	rule(".txn-history-timeline",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
	)
	rule(".txn-history-entry",
		display("flex"),
		flexDirection("column"),
		gap("0.25rem"),
		padding("0.7rem 0.85rem"),
		borderRadius("var(--radius-md)"),
		border(hair),
		borderLeft("3px solid var(--accent)"),
		background("var(--bg-elev)"),
	)
	rule(".txn-receipt-stage",
		display("flex"),
		alignItems("center"),
		justifyContent("center"),
		padding("1rem"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("var(--bg-elev)"),
		minHeight("240px"),
	)

	// --- Responsive Refinements -------------------------------------------------
	ruleMedia("(max-width: 760px)", ".txn-hero",
		padding("0.95rem 1rem"),
	)
	ruleMedia("(max-width: 760px)", ".txn-hero-kpis",
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
	)
	ruleMedia("(max-width: 640px)", ".bento-ledger .txn-toolbar-shell, .bento-ledger .txn-toolbar-card",
		padding("0.75rem 0.85rem"),
	)
	ruleMedia("(max-width: 640px)", ".bento-ledger .txn-view-strip",
		marginLeft("0"),
		width("100%"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".txn-hero, .txn-kpi-card, .bento-ledger .txn-table tbody tr",
		transition("none"),
	)
}
