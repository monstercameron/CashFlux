// SPDX-License-Identifier: MIT

package styles

// registerBudgetsPolish delivers the glanceable, readable Budgets redesign:
//   - Shared two-gap spacing standard (var(--gap-panel) = 16px between top-level
//     panels, var(--gap-item) = 10px between sibling cards/rows/KPIs);
//   - Zero double-boxing by stripping redundant outer .bento-budgets > .w chrome;
//   - Carded Status Hero (.budget-hero) with semantic tone stripe, proportional
//     3-segment Budget Health Pulse bar, and 4 balanced KPI cards;
//   - Structured command bar + quick health filter pill rail (.bud-filter-bar);
//   - Collision-free Compact list rows (.budget-crow) with clear spacing around
//     "of", calm semantic status pills, and readable secondary notes;
//   - Calm 2-column responsive Full cards (.budget-grid) with clean top-to-bottom
//     hierarchy (Title → Figures & 10px track → Status & Notes → Footer actions);
//   - Cohesive Unbudgeted spending panel and single-bordered collapsible folds
//     (Recurring bills, Plan the year, Savings & investments).
//
// 100% canonical theme tokens — zero hardcoded hex colors.
func registerBudgetsPolish() {
	const (
		serif    = fontSerif
		hair     = "1px solid color-mix(in srgb, var(--border) 68%, transparent)"
		track    = "color-mix(in srgb, var(--text) 10%, transparent)"
		gapPanel = "var(--gap-panel)"
		gapItem  = "var(--gap-item)"
	)

	// --- Canvas Rhythm & Zero Double-Boxing -------------------------------------
	rule(".bento-budgets",
		gap(gapPanel),
	)
	rule(".bento-budgets .card",
		margin("0"),
	)
	rule(".bento-budgets > .w",
		padding("0"),
		border("none"),
		background("transparent"),
		boxShadow("none"),
	)
	rule(".bento-budgets > .w > .wbody",
		padding("0"),
	)

	// --- Glanceable Budgets Status Hero (.budget-hero) --------------------------
	rule(".bento-budgets .budget-hero",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
		padding("var(--space-4) var(--space-5) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
		boxShadow("var(--rail-accent)"),
		transition("var(--card-transition)"),
	)
	rule(".bento-budgets .budget-hero.budget-hero-positive",
		boxShadow("var(--rail-up)"),
		background("linear-gradient(135deg, color-mix(in srgb, var(--up) 7%, var(--bg-card)), var(--bg-card) 58%)"),
	)
	rule(".bento-budgets .budget-hero.budget-hero-attention",
		boxShadow("var(--rail-warn)"),
		background("linear-gradient(135deg, color-mix(in srgb, var(--warn) 7%, var(--bg-card)), var(--bg-card) 58%)"),
	)
	rule(".bento-budgets .budget-hero.budget-hero-danger",
		boxShadow("var(--rail-danger)"),
		background("linear-gradient(135deg, color-mix(in srgb, var(--danger) 7%, var(--bg-card)), var(--bg-card) 58%)"),
	)
	rule(".bento-budgets .budget-hero.budget-hero-neutral",
		boxShadow("var(--rail-muted)"),
	)

	rule(".bud-hero-top",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-2) var(--space-4)"),
		flexWrap("wrap"),
	)
	rule(".bud-hero-eyebrow",
		margin("0"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.09em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
	)

	// Keep PageHeadline inside the hero crisp and airy.
	rule(".bento-budgets .budget-hero .page-headline",
		margin("0"),
		padding("0"),
		border("none"),
		background("transparent"),
	)
	rule(".bento-budgets .budget-hero .page-headline-figure",
		fontFamily(serif),
		fontSize("var(--font-size-hero)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("-0.02em"),
		color("var(--text)"),
	)
	rule(".bento-budgets .budget-hero .page-headline-attention",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2) var(--space-3)"),
		marginTop("var(--space-1)"),
	)
	rule(".bento-budgets .bud3-attention-link",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-1) var(--space-3)"),
		borderRadius("var(--radius-lg)"),
		border("1px solid color-mix(in srgb, var(--warn) 38%, transparent)"),
		background("color-mix(in srgb, var(--warn) 13%, transparent)"),
		color("var(--warn)"),
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		textDecoration("none"),
		transition("background var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".bento-budgets .bud3-attention-link:hover",
		background("color-mix(in srgb, var(--warn) 20%, transparent)"),
		borderColor("color-mix(in srgb, var(--warn) 56%, transparent)"),
	)
	rule(".bento-budgets .budget-hero.budget-hero-danger .bud3-attention-link",
		borderColor("color-mix(in srgb, var(--danger) 40%, transparent)"),
		background("color-mix(in srgb, var(--danger) 13%, transparent)"),
		color("var(--danger)"),
	)
	rule(".bento-budgets .budget-hero.budget-hero-danger .bud3-attention-link:hover",
		background("color-mix(in srgb, var(--danger) 20%, transparent)"),
		borderColor("color-mix(in srgb, var(--danger) 58%, transparent)"),
	)
	rule(".bento-budgets .bud3-attention-separator",
		display("none"),
	)

	// Proportional 3-segment Budget Health Pulse bar + legend.
	rule(".bud-pulse",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		paddingTop("var(--space-1)"),
	)
	rule(".bud-pulse-bar",
		display("flex"),
		width("100%"),
		height("10px"),
		borderRadius("var(--radius-pill)"),
		overflow("hidden"),
		gap("var(--space-1)"),
		background(track),
	)
	rule(".bud-pulse-seg",
		height("100%"),
		minWidth("4px"),
		transition("width var(--motion-data) var(--var(--ease-standard)-standard)"),
	)
	rule(".bud-pulse-seg.is-ontrack",
		background("var(--up)"),
	)
	rule(".bud-pulse-seg.is-near",
		background("var(--warn)"),
	)
	rule(".bud-pulse-seg.is-over",
		background("var(--danger)"),
	)
	rule(".bud-pulse-legend",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2) var(--space-4)"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".bud-pulse-item",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		fontVariantNumeric("tabular-nums"),
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".bud-pulse-dot",
		display("inline-block"),
		width("8px"),
		height("8px"),
		borderRadius("var(--radius-pill)"),
		flexShrink("0"),
	)
	rule(".bud-pulse-dot.is-ontrack",
		background("var(--up)"),
	)
	rule(".bud-pulse-dot.is-near",
		background("var(--warn)"),
	)
	rule(".bud-pulse-dot.is-over",
		background("var(--danger)"),
	)
	rule(".bud-pulse-elapsed",
		marginLeft("auto"),
		fontVariantNumeric("tabular-nums"),
		color("var(--text-dim)"),
		fontWeight("var(--font-weight-medium)"),
	)

	// 4 balanced KPI cards inside the Budgets hero.
	rule(".bud-hero-kpis",
		display("grid"),
		gridTemplateColumns("repeat(4, minmax(0, 1fr))"),
		gap(gapItem),
	)
	rule(".bud-hero-kpi",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("color-mix(in srgb, var(--bg-elev) 74%, var(--bg-card))"),
	)
	rule(".bud-hero-kpi-k",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.07em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
		lineHeight("1.25"),
	)
	rule(".bud-hero-kpi-v",
		fontFamily(serif),
		fontSize("var(--font-size-2xl)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1.15"),
		color("var(--text)"),
		fontVariantNumeric("tabular-nums"),
		whiteSpace("nowrap"),
		overflow("hidden"),
		textOverflow("ellipsis"),
	)
	rule(".bud-hero-kpi-v.is-up",
		color("var(--up)"),
	)
	rule(".bud-hero-kpi-v.is-warn",
		color("var(--warn)"),
	)
	rule(".bud-hero-kpi-v.is-down",
		color("var(--danger)"),
	)
	rule(".bud-hero-kpi-sub",
		fontSize("var(--font-size-xs)"),
		lineHeight("1.35"),
		color("var(--text-dim)"),
		fontVariantNumeric("tabular-nums"),
	)

	// Calm, well-separated "More budget details" disclosure inside hero.
	rule(".bento-budgets .bud2-status-details",
		marginTop("var(--space-1)"),
		paddingTop("var(--space-3)"),
		borderTop(hair),
	)
	rule(".bento-budgets .bud2-status-details > summary",
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text-dim)"),
		cursor("pointer"),
	)
	rule(".bento-budgets .bud2-status-details > summary:hover",
		color("var(--text)"),
	)

	// --- Main Budgets List Card + 2-Row Command Bar -----------------------------
	rule(".bento-budgets > .w[data-widget=\"budget-list\"] > .wbody > .card",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
		padding("var(--space-4) var(--space-4) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
	)
	rule(".bento-budgets > .w[data-widget=\"budget-list\"] .card-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		margin("0"),
		paddingBottom("var(--space-3)"),
		borderBottom(hair),
	)
	rule(".bud-list-body",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
	)
	rule(".bento-budgets .budlist-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap(gapItem),
		margin("0"),
		padding("0"),
	)
	rule(".bento-budgets .budlist-head .budget-search",
		flex("1 1 240px"),
		minWidth("180px"),
		maxWidth("420px"),
	)
	rule(".bento-budgets .budlist-head .budget-search-input",
		height("36px"),
		borderRadius("var(--radius-lg)"),
	)
	rule(".bento-budgets .budlist-head .budgets-tb",
		margin("0"),
		marginLeft("auto"),
	)
	rule(".bento-budgets .budlist-head .budgets-tb .filter-toolbar-actions",
		display("inline-flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
	)
	rule(".bento-budgets .budlist-head .budgets-tb .btn-tool",
		height("36px"),
		borderRadius("var(--radius-lg)"),
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
	)

	// Quick Health Filter Rail (matches Goals' filter rail) + Adherence View toggle.
	rule(".bud-filter-bar",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		padding("var(--space-2) var(--space-3)"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("color-mix(in srgb, var(--bg-elev) 48%, var(--bg-card))"),
	)
	rule(".bud-filter-left",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		minWidth("0"),
	)
	rule(".bud-glance-toggle",
		prop("appearance", "none"),
		marginLeft("auto"),
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		height("30px"),
		padding("0 var(--space-3)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
		color("var(--text-dim)"),
		font("inherit"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		whiteSpace("nowrap"),
		cursor("pointer"),
		transition("background var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".bud-glance-toggle:hover",
		color("var(--text)"),
		borderColor("color-mix(in srgb, var(--accent) 45%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 8%, var(--bg-card))"),
	)
	rule(".bud-glance-toggle.is-on",
		borderColor("color-mix(in srgb, var(--accent) 52%, transparent)"),
		background("color-mix(in srgb, var(--accent) 16%, var(--bg-card))"),
		color("var(--text)"),
	)
	rule(".bud-glance-toggle:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)
	rule(".bud-filter-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.08em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
	)
	rule(".bud-filter-group",
		display("inline-flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-1)"),
		padding("var(--space-1)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
	)
	rule(".bud-filter-pill",
		prop("appearance", "none"),
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		gap("var(--space-2)"),
		height("26px"),
		padding("0 var(--space-3)"),
		borderRadius("var(--radius-md)"),
		border("1px solid transparent"),
		background("transparent"),
		color("var(--text-dim)"),
		font("inherit"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		whiteSpace("nowrap"),
		cursor("pointer"),
		transition("background var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".bud-filter-pill:hover",
		color("var(--text)"),
		background("color-mix(in srgb, var(--text) 6%, transparent)"),
	)
	rule(".bud-filter-pill.is-on",
		background("color-mix(in srgb, var(--accent) 16%, var(--bg-card))"),
		borderColor("color-mix(in srgb, var(--accent) 42%, transparent)"),
		color("var(--text)"),
	)
	rule(".bud-filter-pill:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)
	rule(".bud-filter-count",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		minWidth("18px"),
		height("17px"),
		padding("0 var(--space-1)"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--text) 10%, transparent)"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		lineHeight("1"),
	)
	rule(".bud-filter-pill.is-tone-warn .bud-filter-count",
		background("color-mix(in srgb, var(--warn) 18%, transparent)"),
		color("var(--warn)"),
	)
	rule(".bud-filter-pill.is-tone-danger .bud-filter-count",
		background("color-mix(in srgb, var(--danger) 18%, transparent)"),
		color("var(--danger)"),
	)
	rule(".bud-filter-pill.is-tone-up .bud-filter-count",
		background("color-mix(in srgb, var(--up) 18%, transparent)"),
		color("var(--up)"),
	)
	rule(".bud-filter-empty",
		display("flex"),
		flexDirection("column"),
		alignItems("center"),
		justifyContent("center"),
		gap(gapItem),
		padding("var(--space-5) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-dashed)"),
		prop("text-align", "center"),
	)

	// --- Collision-Free, Ultra-Readable Compact Rows (.budget-clist / .budget-crow) ---
	rule(".bento-budgets .budget-clist",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
	)
	rule(".bento-budgets .budget-crow",
		display("grid"),
		gridTemplateColumns("minmax(185px, 1.3fr) minmax(245px, max-content) minmax(135px, 0.9fr) minmax(98px, auto) 78px"),
		prop("grid-template-areas", `"name figures bar status actions" "sub sub sub sub sub"`),
		alignItems("center"),
		gap("var(--space-1) var(--space-4)"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("color-mix(in srgb, var(--bg-elev) 72%, var(--bg-card))"),
		boxShadow("var(--rail-up)"),
		transition("var(--card-transition)"),
	)
	rule(".bento-budgets .budget-crow:hover",
		borderColor("color-mix(in srgb, var(--accent) 40%, var(--border))"),
		background("var(--bg-elev)"),
	)
	rule(".bento-budgets .budget-crow.is-near, .bento-budgets .budget-crow.is-risk",
		boxShadow("var(--rail-warn)"),
		background("color-mix(in srgb, var(--warn) 5%, var(--bg-elev))"),
	)
	rule(".bento-budgets .budget-crow.is-over",
		boxShadow("var(--rail-danger)"),
		background("color-mix(in srgb, var(--danger) 6%, var(--bg-elev))"),
	)
	// Name cell: flex with strict overflow containment so rollover/cover badges
	// NEVER bleed into the figures column.
	rule(".bento-budgets .budget-crow-head",
		prop("grid-area", "name"),
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		minWidth("0"),
		overflow("hidden"),
	)
	rule(".bento-budgets .budget-crow-name",
		flex("0 1 auto"),
		minWidth("0"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-md)"),
		color("var(--text)"),
	)
	rule(".bento-budgets .budget-crow-head .budget-rollover-badge",
		flexShrink("0"),
	)
	rule(".bento-budgets .budget-crow-head .budget-rollover-pill",
		fontSize("var(--font-size-xs)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		whiteSpace("nowrap"),
	)
	// Keep the compact row note trigger as a crisp icon; hover/click opens the
	// full note popover/editor instead of squeezing a 2-letter truncated snippet.
	rule(".bento-budgets .budget-crow-head .budget-crow-notes-text",
		display("none"),
	)
	rule(".bento-budgets .budget-crow-head .budget-crow-notes",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		padding("var(--space-1)"),
		borderRadius("var(--radius-sm)"),
		color("var(--text-dim)"),
		flexShrink("0"),
	)
	rule(".bento-budgets .budget-crow-head .budget-crow-notes:hover",
		color("var(--text)"),
		background("color-mix(in srgb, var(--text) 8%, transparent)"),
	)
	// Figures cell: clear spacing around "of" (fixes "$242.50of$205.20") and
	// strong tabular hierarchy between spent, limit, and remaining/over.
	rule(".bento-budgets .budget-crow-figures",
		prop("grid-area", "figures"),
		display("flex"),
		alignItems("baseline"),
		justifyContent("flex-end"),
		minWidth("0"),
		whiteSpace("nowrap"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".bento-budgets .budget-crow-amt",
		display("inline-flex"),
		alignItems("baseline"),
		whiteSpace("nowrap"),
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
	)
	rule(".bento-budgets .budget-crow-spent",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".bento-budgets .budget-crow-limit",
		margin("0 var(--space-1)"),
		color("var(--text-dim)"),
		fontWeight("var(--font-weight-regular)"),
	)
	rule(".bento-budgets .budget-crow-limit-btn",
		background("transparent"),
		color("var(--text)"),
		fontWeight("var(--font-weight-semibold)"),
		padding("var(--space-1) var(--space-1)"),
		borderRadius("var(--radius-sm)"),
		textDecoration("underline"),
		prop("text-decoration-color", "color-mix(in srgb, var(--text-dim) 55%, transparent)"),
		textUnderlineOffset("3px"),
	)
	rule(".bento-budgets .budget-crow-limit-btn:hover",
		background("color-mix(in srgb, var(--accent) 14%, transparent)"),
		prop("text-decoration-color", "var(--accent)"),
	)
	rule(".bento-budgets .budget-crow-fig-separator",
		margin("0 var(--space-2)"),
		color("var(--text-faint)"),
	)
	rule(".bento-budgets .budget-crow-left",
		color("var(--text-dim)"),
		fontWeight("var(--font-weight-medium)"),
		background("transparent"),
	)
	rule(".bento-budgets .budget-crow-left.text-down, .bento-budgets .budget-crow-left.is-over",
		color("var(--danger)"),
		fontWeight("var(--font-weight-semibold)"),
		background("transparent"),
	)

	// Crisp 8px bar track in compact rows.
	rule(".bento-budgets .budget-crow-bar",
		prop("grid-area", "bar"),
		position("relative"),
		display("block"),
		width("100%"),
		minWidth("0"),
		height("8px"),
		borderRadius("var(--radius-pill)"),
		background(track),
		overflow("visible"),
		alignSelf("center"),
	)
	rule(".bento-budgets .budget-crow-bar .bar-fill",
		height("8px"),
		borderRadius("var(--radius-pill)"),
		background("var(--accent)"),
	)
	rule(".bento-budgets .budget-crow-bar .bar-fill.near",
		background("var(--warn)"),
	)
	rule(".bento-budgets .budget-crow-bar .bar-fill.over",
		background("var(--danger)"),
	)

	// Crisp semantic status pills in compact rows.
	rule(".bento-budgets .budget-crow-chip",
		prop("grid-area", "status"),
		justifySelf("start"),
		display("inline-flex"),
		alignItems("center"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.02em"),
		whiteSpace("nowrap"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
		color("var(--text-dim)"),
	)
	rule(".bento-budgets .budget-crow-chip.is-danger",
		background("color-mix(in srgb, var(--danger) 16%, transparent)"),
		borderColor("color-mix(in srgb, var(--danger) 38%, transparent)"),
		color("color-mix(in srgb, var(--danger) 42%, var(--text))"),
	)
	rule("[data-theme=\"light\"] .bento-budgets .budget-crow-chip.is-danger",
		color("color-mix(in srgb, var(--danger) 82%, var(--text))"),
	)
	rule(".bento-budgets .budget-crow.is-over .budget-cadence, .bento-budgets .budget.is-over .budget-cadence, .bento-budgets .budget-crow.is-over .budget-sub, .bento-budgets .budget.is-over .budget-sub",
		color("color-mix(in srgb, var(--text) 78%, var(--bg-card)) !important"),
	)
	rule(".bento-budgets .budget-crow-chip.is-warn",
		background("color-mix(in srgb, var(--warn) 16%, transparent)"),
		borderColor("color-mix(in srgb, var(--warn) 38%, transparent)"),
		color("var(--warn)"),
	)

	// Quiet, well-spaced secondary info & rollover lines beneath compact row.
	rule(".bento-budgets .budget-crow-sub",
		prop("grid-area", "sub"),
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-1) var(--space-4)"),
		paddingTop("var(--space-2)"),
		marginTop("var(--space-1)"),
		borderTop(hair),
		fontSize("var(--font-size-xs)"),
		lineHeight("1.4"),
		color("var(--text-dim)"),
	)
	rule(".bento-budgets .budget-crow-sub:empty",
		display("none"),
	)
	rule(".bento-budgets .budget-crow-rollover",
		prop("grid-column", "1 / -1"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".bento-budgets .budget-crow-rollover:empty",
		display("none"),
	)
	rule(".bento-budgets .budget-crow-actions",
		prop("grid-area", "actions"),
		display("inline-flex"),
		alignItems("center"),
		justifyContent("flex-end"),
		gap("var(--space-1)"),
		order("0"),
	)

	// --- Calm 2-Column Full Cards (.budget-grid / .budget) ----------------------
	rule(".bento-budgets .budget-grid",
		display("grid"),
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		gap(gapItem),
		alignItems("stretch"),
	)
	rule(".bento-budgets .budget",
		position("relative"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		minHeight("0"),
		padding("var(--space-4) var(--space-4) var(--space-4)"),
		margin("0"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--bg-elev) 78%, var(--bg-card))"),
		boxShadow("var(--rail-up)"),
		transition("var(--card-transition)"),
	)
	rule(".bento-budgets .budget:hover",
		borderColor("color-mix(in srgb, var(--accent) 42%, var(--border))"),
		background("var(--bg-elev)"),
		transform("none"),
		boxShadow("var(--rail-up)"),
	)
	rule(".bento-budgets .budget.is-near, .bento-budgets .budget.is-risk",
		boxShadow("var(--rail-warn)"),
		background("color-mix(in srgb, var(--warn) 5%, var(--bg-elev))"),
	)
	rule(".bento-budgets .budget.is-near:hover, .bento-budgets .budget.is-risk:hover",
		borderColor("color-mix(in srgb, var(--warn) 46%, var(--border))"),
		boxShadow("var(--rail-warn)"),
	)
	rule(".bento-budgets .budget.is-over",
		boxShadow("var(--rail-danger)"),
		background("color-mix(in srgb, var(--danger) 6%, var(--bg-elev))"),
	)
	rule(".bento-budgets .budget.is-over:hover",
		borderColor("color-mix(in srgb, var(--danger) 46%, var(--border))"),
		boxShadow("var(--rail-danger)"),
	)
	rule(".bento-budgets .budget-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
		marginBottom("0"),
	)
	rule(".bento-budgets .budget-head .row-desc",
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("-0.01em"),
		color("var(--text)"),
		lineHeight("1.25"),
	)

	// Separated Progress Block inside Full cards (clean figures above 10px bar).
	rule(".bento-budgets .budget-progress-block",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		margin("var(--space-1) 0 var(--space-1)"),
	)
	rule(".bento-budgets .budget-progress-block .budget-card-loader-figs",
		display("flex"),
		alignItems("baseline"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
		margin("0"),
		padding("0"),
		background("transparent"),
	)
	rule(".bento-budgets .budget-progress-block .budget-spent",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".bento-budgets .budget-progress-block .budget-limit-btn",
		background("transparent"),
		color("var(--text-dim)"),
		fontWeight("var(--font-weight-semibold)"),
		padding("var(--space-1) var(--space-1)"),
		textDecoration("underline"),
		prop("text-decoration-color", "color-mix(in srgb, var(--text-dim) 50%, transparent)"),
		textUnderlineOffset("3px"),
	)
	rule(".bento-budgets .budget-progress-block .budget-limit-btn:hover",
		color("var(--text)"),
		background("color-mix(in srgb, var(--accent) 14%, transparent)"),
	)
	rule(".bento-budgets .budget-progress-block .budget-pct",
		fontFamily(serif),
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1"),
		color("var(--text)"),
		padding("0"),
		border("none"),
		background("transparent"),
	)
	rule(".bento-budgets .budget-progress-block .budget-card-loader",
		position("relative"),
		height("10px"),
		minHeight("10px"),
		margin("0"),
		border("none"),
		borderRadius("var(--radius-pill)"),
		background(track),
		overflow("hidden"),
	)
	rule(".bento-budgets .budget-progress-block .budget-card-loader .bar-fill",
		height("100%"),
		borderRadius("var(--radius-pill)"),
		background("var(--accent)"),
	)
	rule(".bento-budgets .budget-progress-block .budget-card-loader .bar-fill.near",
		background("var(--warn)"),
	)
	rule(".bento-budgets .budget-progress-block .budget-card-loader .bar-fill.over",
		background("var(--danger)"),
	)
	rule(".bento-budgets .budget-pace-legend",
		margin("0"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		lineHeight("1.35"),
	)

	// Stack lower content cleanly inside 2-column Full cards so notes/follow-ups
	// never create an awkward empty right column.
	rule(".bento-budgets .budget-lower",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		flex("1 1 auto"),
	)
	rule(".bento-budgets .budget-lower-main",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		flex("1 1 auto"),
		minWidth("0"),
	)
	rule(".bento-budgets .budget-side-col",
		width("100%"),
		maxWidth("none"),
		margin("0"),
		paddingTop("var(--space-2)"),
		borderTop(hair),
		display("flex"),
		flexDirection("column"),
		alignItems("flex-start"),
		gap("var(--space-2)"),
	)
	rule(".bento-budgets .budget-side-col .budget-todos-head",
		alignSelf("flex-start"),
		width("fit-content"),
	)
	rule(".bento-budgets .budget-details-toggle",
		alignSelf("flex-start"),
		width("auto"),
		padding("var(--space-1) var(--space-3)"),
		borderRadius("var(--radius-md)"),
		border("var(--border-hairline)"),
		background("transparent"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".bento-budgets .budget-details-toggle:hover",
		color("var(--text)"),
		borderColor("color-mix(in srgb, var(--accent) 42%, var(--border))"),
		background("color-mix(in srgb, var(--text) 5%, transparent)"),
	)
	rule(".bento-budgets .budget-sub",
		fontSize("var(--font-size-sm)"),
		lineHeight("1.42"),
		color("var(--text-dim)"),
	)
	rule(".bento-budgets .budget-actions",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		marginTop("auto"),
		paddingTop("var(--space-3)"),
		borderTop(hair),
	)

	// --- Unbudgeted Spending Strip (.budget-unbudgeted) -------------------------
	rule(".bento-budgets .budget-unbudgeted",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
		margin("var(--space-1) 0 0"),
		padding("var(--space-4) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("color-mix(in srgb, var(--bg-elev) 58%, transparent)"),
	)
	rule(".bento-budgets .budget-unbudgeted-head",
		display("flex"),
		alignItems("baseline"),
		flexWrap("wrap"),
		gap("var(--space-2) var(--space-3)"),
	)
	rule(".bento-budgets .budget-unbudgeted-title",
		margin("0"),
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".bento-budgets .budget-unbudgeted-all",
		marginLeft("auto"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--accent)"),
	)
	rule(".bento-budgets .budget-unbudgeted-chips",
		display("flex"),
		flexWrap("wrap"),
		gap(gapItem),
		margin("0"),
		padding("0"),
	)
	rule(".bento-budgets .budget-unbudgeted-chip",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-2) var(--space-3)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
		color("var(--text)"),
		fontSize("var(--font-size-sm)"),
		transition("var(--card-transition)"),
	)
	rule(".bento-budgets .budget-unbudgeted-chip:hover",
		borderColor("color-mix(in srgb, var(--accent) 48%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 8%, var(--bg-card))"),
	)
	rule(".bento-budgets .budget-unbudgeted-cta",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		color("var(--accent)"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-xs)"),
	)

	// --- Compressed Adherence Glance Table (.budget-glance) ---------------------
	rule(".budget-glance-wrap",
		display("block"),
		width("100%"),
	)
	rule(".budget-glance",
		display("flex"),
		flexDirection("column"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("color-mix(in srgb, var(--bg-elev) 58%, var(--bg-card))"),
		overflow("hidden"),
	)
	rule(".budget-glance-head",
		display("grid"),
		gridTemplateColumns("minmax(155px, 1.35fr) minmax(145px, auto) minmax(135px, 1.15fr) minmax(98px, auto) minmax(88px, auto) 60px"),
		alignItems("center"),
		gap("0 var(--space-3)"),
		padding("var(--space-2) var(--space-4)"),
		background("var(--bg-elev)"),
		borderBottom("var(--border-hairline)"),
	)
	rule(".budget-glance-th",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.07em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
		whiteSpace("nowrap"),
	)
	rule(".budget-glance-th.is-num",
		textAlign("right"),
	)
	rule(".budget-glance-rows",
		display("flex"),
		flexDirection("column"),
	)
	rule(".budget-glance-row",
		display("grid"),
		gridTemplateColumns("minmax(155px, 1.35fr) minmax(145px, auto) minmax(135px, 1.15fr) minmax(98px, auto) minmax(88px, auto) 60px"),
		alignItems("center"),
		gap("0 var(--space-3)"),
		padding("var(--space-2) var(--space-4)"),
		borderBottom(hair),
		boxShadow("var(--rail-up)"),
		transition("background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".budget-glance-row:last-child",
		borderBottom("none"),
	)
	rule(".budget-glance-row:hover",
		background("color-mix(in srgb, var(--text) 4%, transparent)"),
	)
	rule(".budget-glance-row.is-near, .budget-glance-row.is-risk",
		boxShadow("var(--rail-warn)"),
		background("color-mix(in srgb, var(--warn) 4%, transparent)"),
	)
	rule(".budget-glance-row.is-near:hover, .budget-glance-row.is-risk:hover",
		background("color-mix(in srgb, var(--warn) 8%, transparent)"),
	)
	rule(".budget-glance-row.is-over",
		boxShadow("var(--rail-danger)"),
		background("color-mix(in srgb, var(--danger) 5%, transparent)"),
	)
	rule(".budget-glance-row.is-over:hover",
		background("color-mix(in srgb, var(--danger) 9%, transparent)"),
	)
	rule(".budget-glance-name-btn",
		prop("appearance", "none"),
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		minWidth("0"),
		padding("var(--space-1) 0"),
		border("none"),
		background("transparent"),
		color("var(--text)"),
		font("inherit"),
		textAlign("left"),
		cursor("pointer"),
	)
	rule(".budget-glance-name-btn:hover .budget-glance-name",
		color("var(--accent)"),
		textDecoration("underline"),
		textUnderlineOffset("3px"),
	)
	rule(".budget-glance-name-btn:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
		borderRadius("var(--radius-sm)"),
	)
	rule(".budget-glance-dot",
		width("7px"),
		height("7px"),
		borderRadius("var(--radius-pill)"),
		flexShrink("0"),
		background("var(--up)"),
	)
	rule(".budget-glance-dot.is-near, .budget-glance-dot.is-risk",
		background("var(--warn)"),
	)
	rule(".budget-glance-dot.is-over",
		background("var(--danger)"),
	)
	rule(".budget-glance-name",
		minWidth("0"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".budget-glance-spend",
		display("inline-flex"),
		alignItems("baseline"),
		justifyContent("flex-end"),
		gap("var(--space-1)"),
		whiteSpace("nowrap"),
		fontVariantNumeric("tabular-nums"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".budget-glance-spent",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".budget-glance-sep",
		color("var(--text-faint)"),
	)
	rule(".budget-glance-limit",
		color("var(--text-dim)"),
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".budget-glance-bar-cell",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		minWidth("0"),
	)
	rule(".budget-glance-track",
		position("relative"),
		flex("1 1 auto"),
		height("7px"),
		borderRadius("var(--radius-pill)"),
		background(track),
		overflow("visible"),
	)
	rule(".budget-glance-fill",
		display("block"),
		height("100%"),
		borderRadius("var(--radius-pill)"),
		background("var(--up)"),
		transition("width var(--motion-data) var(--var(--ease-standard)-standard)"),
	)
	rule(".budget-glance-fill.is-near, .budget-glance-fill.is-risk",
		background("var(--warn)"),
	)
	rule(".budget-glance-fill.is-over",
		background("var(--danger)"),
	)
	rule(".budget-glance-pace",
		position("absolute"),
		top("-2px"),
		bottom("-2px"),
		width("2px"),
		borderRadius("var(--radius-sm)"),
		background("var(--text-dim)"),
		opacity("0.75"),
		prop("pointer-events", "none"),
	)
	rule(".budget-glance-pct",
		minWidth("3.1ch"),
		textAlign("right"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text-dim)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".budget-glance-delta",
		textAlign("right"),
		whiteSpace("nowrap"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text-dim)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".budget-glance-delta.is-over",
		color("var(--danger)"),
	)
	rule(".budget-glance-status",
		display("inline-flex"),
		alignItems("center"),
	)
	rule(".budget-glance-pill",
		display("inline-flex"),
		alignItems("center"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		whiteSpace("nowrap"),
		border("1px solid color-mix(in srgb, var(--up) 35%, transparent)"),
		background("color-mix(in srgb, var(--up) 13%, transparent)"),
		color("var(--up)"),
	)
	rule(".budget-glance-pill.is-near, .budget-glance-pill.is-risk",
		borderColor("color-mix(in srgb, var(--warn) 38%, transparent)"),
		background("color-mix(in srgb, var(--warn) 15%, transparent)"),
		color("var(--warn)"),
	)
	rule(".budget-glance-pill.is-over",
		borderColor("color-mix(in srgb, var(--danger) 40%, transparent)"),
		background("color-mix(in srgb, var(--danger) 15%, transparent)"),
		color("var(--danger)"),
	)
	rule(".budget-glance-act",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("flex-end"),
		gap("var(--space-1)"),
	)
	rule(".budget-glance-iconbtn",
		width("26px"),
		height("26px"),
		padding("0"),
		borderRadius("var(--radius-md)"),
		color("var(--text-dim)"),
	)
	rule(".budget-glance-iconbtn:hover",
		color("var(--text)"),
		background("color-mix(in srgb, var(--text) 8%, transparent)"),
	)

	// --- Collapsible Planning Panels (Recurring bills, Plan the year, Savings) --
	rule(".bento-budgets .budget-fold, .bento-budgets .budget-annualgrid",
		display("flex"),
		flexDirection("column"),
		gap("0"),
		padding("0"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
		overflow("hidden"),
		transition("var(--card-transition)"),
	)
	rule(".bento-budgets .budget-fold-head, .bento-budgets .budget-annualgrid-head",
		margin("0"),
		padding("0"),
	)
	rule(".bento-budgets .budget-fold-toggle, .bento-budgets .budget-annualgrid-toggle",
		width("100%"),
		padding("var(--space-4) var(--space-4)"),
		border("none"),
		borderRadius("0"),
		background("transparent"),
		color("var(--text)"),
		fontSize("var(--font-size-md)"),
		transition("background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".bento-budgets .budget-fold-toggle:hover, .bento-budgets .budget-annualgrid-toggle:hover",
		background("color-mix(in srgb, var(--bg-elev) 60%, transparent)"),
	)
	// Savings fold (still uses Fragment children) keeps container padding;
	// Recurring (.brc-body-wrap) and Plan the year (.bag-body) own their own
	// inner padding so sticky scroll tables never bleed on the left edge.
	rule(".bento-budgets .zbb-savings.budget-fold > :not(.budget-fold-head)",
		padding("0 var(--space-4) var(--space-4)"),
	)

	// --- Redesigned Recurring Bills (.brc-body-wrap) ----------------------------
	rule(".bento-budgets .brc-body-wrap",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
		padding("var(--space-4) var(--space-4) var(--space-4)"),
		borderTop(hair),
	)
	rule(".brc-summary-hero",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
		padding("var(--space-4) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("color-mix(in srgb, var(--bg-elev) 58%, var(--bg-card))"),
	)
	rule(".bento-budgets .brc-head",
		display("flex"),
		alignItems("baseline"),
		justifyContent("space-between"),
		gap("var(--space-2) var(--space-3)"),
		flexWrap("wrap"),
		margin("0"),
	)
	rule(".bento-budgets .brc-total-val",
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".bento-budgets .brc-desc",
		margin("0"),
		lineHeight("1.4"),
	)
	rule(".brc-kpis",
		display("grid"),
		gridTemplateColumns("repeat(3, minmax(0, 1fr))"),
		gap(gapItem),
	)
	rule(".brc-kpi",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
		padding("var(--space-3) var(--space-3)"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("var(--bg-card)"),
	)
	rule(".brc-kpi.is-covered",
		boxShadow("var(--rail-up)"),
	)
	rule(".brc-kpi.is-unbudgeted",
		boxShadow("var(--rail-warn)"),
	)
	rule(".brc-kpi-k",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.07em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
	)
	rule(".brc-kpi-v",
		fontFamily(serif),
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1.15"),
		color("var(--text)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".brc-kpi-v.is-up",
		color("var(--up)"),
	)
	rule(".brc-kpi-v.is-warn",
		color("var(--warn)"),
	)
	rule(".brc-kpi-sub",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".brc-cov-bar",
		display("flex"),
		width("100%"),
		height("8px"),
		borderRadius("var(--radius-pill)"),
		overflow("hidden"),
		gap("var(--space-1)"),
		background(track),
	)
	rule(".brc-cov-seg",
		height("100%"),
		minWidth("4px"),
		transition("width var(--motion-data) var(--var(--ease-standard)-standard)"),
	)
	rule(".brc-cov-seg.is-covered",
		background("var(--up)"),
	)
	rule(".brc-cov-seg.is-unbudgeted",
		background("var(--warn)"),
	)

	rule(".brc-columns",
		display("grid"),
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		gap(gapItem),
		alignItems("start"),
	)
	rule(".bento-budgets .brc-section",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		margin("0"),
		padding("var(--space-4) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("color-mix(in srgb, var(--bg-elev) 42%, var(--bg-card))"),
	)
	rule(".bento-budgets .brc-section.is-covered",
		borderTop("2px solid color-mix(in srgb, var(--up) 65%, transparent)"),
	)
	rule(".bento-budgets .brc-section.is-unbudgeted",
		borderTop("2px solid color-mix(in srgb, var(--warn) 65%, transparent)"),
	)
	rule(".bento-budgets .brc-section-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		paddingBottom("var(--space-2)"),
		borderBottom(hair),
	)
	rule(".bento-budgets .brc-section-title",
		margin("0"),
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".bento-budgets .brc-section-total",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text-dim)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--text) 7%, transparent)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".bento-budgets .brc-rows",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		margin("0"),
		padding("0"),
		prop("list-style", "none"),
	)
	rule(".bento-budgets .brc-row",
		padding("var(--space-2) var(--space-3)"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("var(--bg-card)"),
		transition("border-color var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".bento-budgets .brc-row:hover",
		borderColor("color-mix(in srgb, var(--accent) 36%, var(--border))"),
		background("color-mix(in srgb, var(--bg-elev) 75%, var(--bg-card))"),
	)
	rule(".bento-budgets .brc-unbudgeted-row .brc-label",
		flex("1 1 auto"),
		minWidth("0"),
	)
	rule(".bento-budgets .brc-unbudgeted-row .brc-amt",
		flexShrink("0"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".bento-budgets .brc-foot",
		display("flex"),
		alignItems("center"),
		justifyContent("flex-end"),
		margin("0"),
		paddingTop("var(--space-2)"),
		borderTop(hair),
	)
	rule(".bento-budgets .brc-foot .btn",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)

	// --- Redesigned Plan the Year (.bag-body) -----------------------------------
	rule(".bento-budgets .bag-body",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
		padding("var(--space-4) var(--space-4) var(--space-4)"),
		borderTop(hair),
	)
	rule(".bag-kpis",
		display("grid"),
		gridTemplateColumns("repeat(3, minmax(0, 1fr))"),
		gap(gapItem),
	)
	rule(".bag-kpi",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("color-mix(in srgb, var(--bg-elev) 64%, var(--bg-card))"),
	)
	rule(".bag-kpi-k",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.07em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
	)
	rule(".bag-kpi-v",
		fontFamily(serif),
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1.15"),
		color("var(--text)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".bag-kpi-v.is-up",
		color("var(--up)"),
	)
	rule(".bag-kpi-v.is-down",
		color("var(--danger)"),
	)
	rule(".bag-kpi-sub",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".bag-toolbar",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap("var(--space-2) var(--space-4)"),
		padding("var(--space-2) var(--space-3)"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("color-mix(in srgb, var(--bg-elev) 50%, var(--bg-card))"),
	)
	rule(".bento-budgets .bag-toolbar .budget-annualgrid-year",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		padding("var(--space-1)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
	)
	rule(".bento-budgets .bag-toolbar .budget-annualgrid-year .btn",
		width("28px"),
		height("28px"),
		padding("0"),
		border("none"),
		background("transparent"),
		borderRadius("var(--radius-md)"),
	)
	rule(".bento-budgets .bag-toolbar .budget-annualgrid-year .btn:hover",
		background("color-mix(in srgb, var(--text) 8%, transparent)"),
	)
	rule(".bento-budgets .bag-toolbar .budget-annualgrid-winbar",
		display("inline-flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-1)"),
		margin("0"),
		padding("var(--space-1) var(--space-1)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
	)
	rule(".bento-budgets .bag-toolbar .budget-annualgrid-winlabel",
		padding("0 var(--space-2)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.06em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
	)
	rule(".bento-budgets .bag-toolbar .budget-annualgrid-scenario",
		marginLeft("auto"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-card)"),
	)
	rule(".bag-meta-bar",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap("var(--space-2) var(--space-4)"),
		padding("0 var(--space-1)"),
	)
	rule(".bag-tip",
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
	)

	// CRITICAL fix: zero horizontal padding on .budget-annualgrid-scroll so
	// scrolled month columns NEVER peek to the left of sticky column 0, and
	// explicit table-scoped z-index so .budget-annualgrid-corner beats
	// `.budget-annualgrid-table thead th` (specificity 0,1,2) and stays above
	// scrolling month headers.
	rule(".bento-budgets .budget-annualgrid-scroll",
		padding("0"),
		margin("0"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-card)"),
	)
	rule(".bento-budgets .budget-annualgrid-table thead th.budget-annualgrid-corner",
		position("sticky"),
		left("0"),
		top("0"),
		zIndex("6"),
		textAlign("left"),
		background("var(--bg-elev)"),
		boxShadow("2px 0 6px -2px color-mix(in srgb, var(--bg) 55%, transparent)"),
	)
	rule(".bento-budgets .budget-annualgrid-table tfoot th.budget-annualgrid-corner",
		position("sticky"),
		left("0"),
		bottom("0"),
		zIndex("6"),
		textAlign("left"),
		background("var(--bg-elev)"),
		boxShadow("2px 0 6px -2px color-mix(in srgb, var(--bg) 55%, transparent)"),
	)
	rule(".bento-budgets .budget-annualgrid-table tbody th.budget-annualgrid-rowhead",
		position("sticky"),
		left("0"),
		zIndex("4"),
		background("var(--bg-card)"),
		boxShadow("2px 0 6px -2px color-mix(in srgb, var(--bg) 55%, transparent)"),
	)
	rule(".bento-budgets .budget-annualgrid-td.is-over",
		background("color-mix(in srgb, var(--danger) 10%, transparent)"),
	)
	rule(".bento-budgets .budget-annualgrid-td.is-over .budget-annualgrid-actual",
		color("var(--danger)"),
	)
	rule(".bento-budgets .budget-annualgrid-td.is-underfunded",
		background("color-mix(in srgb, var(--warn) 16%, transparent)"),
		boxShadow("inset 2px 0 0 var(--warn)"),
	)
	rule(".bento-budgets .budget-annualgrid-td.is-underfunded .budget-annualgrid-projected, .bento-budgets .budget-annualgrid-td.is-underfunded .budget-annualgrid-actual",
		color("var(--warn)"),
	)

	// --- Shared Modal Spacing Alignment for Budgets Modals ----------------------
	rule(".zbb-basis-modal, .zbb-basis-wrap, .autobudget-body",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
	)

	// --- Responsive Breakpoints -------------------------------------------------
	// The compact row follows the width of the content pane, not the viewport, so
	// an expanded rail cannot push its columns past the row's edge. The five
	// default columns need about 910px of pane, the tightened five about 810px,
	// and below that the row stacks.
	ruleContentMax(920, ".bento-budgets .budget-crow",
		gridTemplateColumns("minmax(150px, 1.15fr) minmax(225px, max-content) minmax(100px, 0.8fr) auto 76px"),
		gap("var(--space-1) var(--space-3)"),
	)
	ruleContentMax(820, ".bento-budgets .budget-crow",
		gridTemplateColumns("minmax(0, 1fr) auto 76px"),
		prop("grid-template-areas", `"name status actions" "figures figures figures" "bar bar bar" "sub sub sub"`),
		gap("var(--space-2) var(--space-3)"),
	)
	ruleContentMax(820, ".bento-budgets .budget-crow-figures",
		justifyContent("flex-start"),
		minWidth("0"),
		flexWrap("wrap"),
	)
	ruleMedia("(max-width: 980px)", ".bud-hero-kpis",
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
	)
	ruleMedia("(max-width: 920px)", ".budget-glance-head, .budget-glance-row",
		gridTemplateColumns("minmax(130px, 1.2fr) minmax(125px, auto) minmax(95px, 1fr) minmax(80px, auto) 56px"),
	)
	ruleMedia("(max-width: 920px)", ".budget-glance-head .budget-glance-th:nth-child(4), .budget-glance-row .budget-glance-delta",
		display("none"),
	)
	ruleMedia("(max-width: 860px)", ".bento-budgets .budget-grid, .brc-columns",
		gridTemplateColumns("1fr"),
	)
	ruleMedia("(max-width: 720px)", ".brc-kpis, .bag-kpis",
		gridTemplateColumns("1fr"),
	)
	ruleMedia("(max-width: 560px)", ".bud-hero-kpis",
		gridTemplateColumns("1fr"),
	)
	ruleMedia("(max-width: 560px)", ".bud-pulse-elapsed",
		marginLeft("0"),
		width("100%"),
	)

	// ── Plan next month modal (.pnm-*) ───────────────────────────────────────
	rule(".pnm-body",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
	)
	rule(".pnm-ceiling-bar",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
	)
	rule(".pnm-ceiling-field",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
	)
	rule(".pnm-ceiling-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.06em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
		whiteSpace("nowrap"),
	)
	rule(".pnm-ceiling-input-wrap",
		width("9.5rem"),
	)
	rule(".pnm-ceiling-input-wrap input",
		height("36px"),
		textAlign("right"),
		fontVariantNumeric("tabular-nums"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".pnm-summary-card",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
	)
	rule(".pnm-summary-grid",
		display("grid"),
		gridTemplateColumns("repeat(3, minmax(0, 1fr))"),
		gap("var(--space-3)"),
	)
	rule(".pnm-kpi",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		padding("var(--space-2) var(--space-3)"),
		borderRadius("var(--radius-md)"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
		minWidth("0"),
	)
	rule(".pnm-kpi-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.05em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
	)
	rule(".pnm-kpi-val",
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		color("var(--text)"),
		lineHeight("1.2"),
	)
	rule(".pnm-kpi-val.is-up", color("var(--up)"))
	rule(".pnm-kpi-val.is-down", color("var(--down)"))
	rule(".pnm-kpi-sub",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		lineHeight("1.35"),
	)
	rule(".pnm-summary-meta",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		paddingTop("var(--space-2)"),
		borderTop("var(--border-hairline)"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".pnm-uncovered-note",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-md)"),
		background("color-mix(in srgb, var(--warn) 12%, var(--bg-card))"),
		border("1px solid color-mix(in srgb, var(--warn) 32%, transparent)"),
		color("var(--text)"),
		fontSize("var(--font-size-xs)"),
	)
	rule(".pnm-section",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".pnm-section-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
		padding("0 var(--space-1)"),
	)
	rule(".pnm-section-title",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.06em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
	)
	rule(".pnm-list",
		display("flex"),
		flexDirection("column"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
		overflow("hidden"),
	)
	rule(".pnm-row",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		padding("var(--space-3) var(--space-4)"),
		borderBottom("var(--border-hairline)"),
		transition("background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".pnm-row:last-child",
		borderBottom("0"),
	)
	rule(".pnm-row:hover",
		background("color-mix(in srgb, var(--text) 3%, transparent)"),
	)
	rule(".pnm-row.is-locked",
		background("color-mix(in srgb, var(--accent) 6%, var(--bg-card))"),
	)
	rule(".pnm-row-main",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
	)
	rule(".pnm-row-left",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		minWidth("0"),
		flex("1 1 auto"),
	)
	rule(".pnm-lock-pill",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-md)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		whiteSpace("nowrap"),
		cursor("pointer"),
		flexShrink("0"),
	)
	rule(".pnm-lock-pill.is-locked",
		borderColor("color-mix(in srgb, var(--accent) 45%, transparent)"),
		background("color-mix(in srgb, var(--accent) 14%, var(--bg-card))"),
		color("var(--text)"),
	)
	rule(".pnm-row-text",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
		flex("1 1 auto"),
	)
	rule(".pnm-row-title-line",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		minWidth("0"),
	)
	rule(".pnm-row-name",
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".pnm-cadence-pill",
		display("inline-flex"),
		alignItems("center"),
		padding("var(--space-0) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--text) 8%, transparent)"),
		border("var(--border-hairline)"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		fontVariantNumeric("tabular-nums"),
		whiteSpace("nowrap"),
	)
	rule(".pnm-row-meta",
		display("flex"),
		flexWrap("wrap"),
		gap("var(--space-3)"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".pnm-row-input-wrap",
		width("7.5rem"),
		flexShrink("0"),
	)
	rule(".pnm-row-input-wrap input",
		height("34px"),
		textAlign("right"),
		fontVariantNumeric("tabular-nums"),
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".pnm-unb-actions",
		display("inline-flex"),
		flexWrap("wrap"),
		gap("var(--space-1)"),
		marginTop("var(--space-1)"),
	)
	ruleMedia("(max-width: 560px)", ".pnm-summary-grid",
		gridTemplateColumns("1fr"),
	)

	// Plan next month sticky footer status + explicit over-ceiling confirmation (issue 245).
	rule(".pnm-footer-bar",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap("var(--space-3)"),
		width("100%"),
	)
	rule(".pnm-footer-status",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
	)
	rule(".pnm-footer-figures",
		display("flex"),
		flexWrap("wrap"),
		alignItems("baseline"),
		gap("var(--space-2)"),
		fontSize("var(--font-size-xs)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".pnm-footer-total",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".pnm-footer-delta",
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".pnm-footer-delta.is-up",
		color("var(--accent)"),
	)
	rule(".pnm-footer-delta.is-down",
		color("var(--danger)"),
	)
	rule(".pnm-footer-confirm",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		fontSize("var(--font-size-xs)"),
		color("var(--text)"),
		cursor("pointer"),
	)
	rule(".pnm-footer-actions",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		marginLeft("auto"),
	)

	// Explain overage comparison drawer (issues 244 & 257): size the outer sheet
	// and inner panel identically so the right-aligned amount column and Close
	// button stay strictly inside the desktop viewport.
	rule(".cf-overlay__surface--sheet:has([data-testid=\"budget-overage-explain-panel\"])",
		width("min(520px, 94vw) !important"),
		maxWidth("94vw !important"),
	)
	rule("[data-testid=\"budget-overage-explain-panel\"]",
		width("100%"),
		maxWidth("100%"),
		boxSizing("border-box"),
	)
	rule(".overage-body",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
	)
	rule(".overage-sec",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".overage-sec-head",
		display("flex"),
		alignItems("baseline"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		padding("0 var(--space-1)"),
	)
	rule(".overage-sec-title",
		margin("0"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.04em"),
		textTransform("uppercase"),
		color("var(--text-dim)"),
	)
	rule(".overage-sec-subtotal",
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		whiteSpace("nowrap"),
	)
	rule(".overage-sec-subtotal.is-down", color("var(--danger)"))
	rule(".overage-sec-subtotal.is-warn", color("var(--warn)"))
	rule(".overage-sec-subtotal.is-up", color("var(--accent)"))
	rule(".overage-list",
		display("flex"),
		flexDirection("column"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-md)"),
		overflow("hidden"),
		background("color-mix(in srgb, var(--bg-surface) 40%, var(--bg-card))"),
	)
	rule(".overage-row",
		display("grid"),
		gridTemplateColumns("minmax(0, 1fr) auto"),
		alignItems("center"),
		gap("var(--space-3)"),
		width("100%"),
		padding("var(--space-2-5) var(--space-3)"),
		border("0"),
		borderBottom("var(--border-hairline)"),
		background("transparent"),
		color("var(--text)"),
		textAlign("left"),
		cursor("pointer"),
	)
	rule(".overage-row:last-child",
		borderBottom("0"),
	)
	rule(".overage-row:hover",
		background("color-mix(in srgb, var(--text) 6%, transparent)"),
	)
	rule(".overage-row-text",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
	)
	rule(".overage-row-name",
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text)"),
		overflowWrap("anywhere"),
	)
	rule(".overage-row-sub",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".overage-row-amt",
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		textAlign("right"),
		whiteSpace("nowrap"),
	)
	rule(".overage-row-amt.is-down", color("var(--danger)"))
	rule(".overage-row-amt.is-warn", color("var(--warn)"))
	rule(".overage-row-amt.is-up", color("var(--accent)"))

	// Inline sort selector beside Budgets filter bar (issue 246).
	rule(".bud-filter-right",
		display("inline-flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		marginLeft("auto"),
	)
	rule(".bud-sort-inline",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".bud-sort-select",
		height("32px"),
		padding("0 var(--space-2-5)"),
		fontSize("var(--font-size-xs)"),
	)
}
