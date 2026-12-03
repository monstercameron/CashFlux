// SPDX-License-Identifier: MIT

package styles

// registerDashPolish emits the token-only visual redesign for the Dashboard
// command hero, bento tiles (built-in and custom widgets), and layout-bug fixes
// (Needs attention grouping, Monthly recap double-border, Freshness overflow,
// Goals at a glance proportions). Zero hardcoded hex colors.
func registerDashPolish() {
	const (
		gapPanel = "var(--gap-panel, 16px)"
		gapItem  = "var(--gap-item, 10px)"
		hair     = "1px solid var(--border)"
		hairSoft = "1px solid color-mix(in srgb, var(--border) 72%, transparent)"
	)

	// --- Command Hero (.home-hero.home-hero--summary) ---------------------------
	rule(".home-hero.home-hero--summary",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
		padding("var(--space-5) var(--space-5)"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("linear-gradient(180deg, color-mix(in srgb, var(--accent) 4%, var(--bg-card)) 0%, var(--bg-card) 100%)"),
	)
	rule(".home-hero.home-hero--summary.home-hero--focused",
		padding("var(--space-4) var(--space-5)"),
		gap("var(--space-3)"),
	)

	// Top header row: greeting + date on left, aligned controls on right.
	rule(".dash-hero-bar",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap("var(--space-3)"),
		paddingBottom("var(--space-4)"),
		borderBottom(hairSoft),
	)
	rule(".home-hero.home-hero--summary .home-hero-top",
		display("flex"),
		alignItems("baseline"),
		flexWrap("wrap"),
		gap("var(--space-3)"),
		margin("0"),
		gridColumn("auto"),
		gridRow("auto"),
	)
	rule(".home-hero.home-hero--summary .home-hero-greeting",
		margin("0"),
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("-0.015em"),
		color("var(--text)"),
	)
	rule(".home-hero.home-hero--summary .home-hero-date",
		margin("0"),
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
	)
	rule(".home-hero.home-hero--summary .home-hero-actions",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		margin("0"),
		gridColumn("auto"),
	)
	rule(".home-hero.home-hero--summary .home-hero-actions .btn",
		minHeight("2.25rem"),
		padding("var(--space-2) var(--space-4)"),
		fontSize("var(--font-size-sm)"),
		borderRadius("var(--radius-lg)"),
	)
	rule(".home-hero.home-hero--summary .dash-preset-picker",
		display("flex"),
		alignItems("center"),
		gap("0"),
	)
	rule(".home-hero.home-hero--summary .dash-preset-picker .fctrl",
		minHeight("2.25rem"),
		margin("0"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("color-mix(in srgb, var(--bg) 55%, var(--bg-elev))"),
	)
	// Hide hanging Focus subtitle under the dropdown so toolbar buttons stay on
	// a single crisp horizontal baseline (full description stays in aria/title).
	rule(".home-hero.home-hero--summary .dash-preset-desc",
		display("none"),
	)

	// Main hero body: Net worth headline on left, glanceable KPI strip on right.
	rule(".dash-hero-grid",
		display("grid"),
		gridTemplateColumns("minmax(260px, 1.05fr) minmax(320px, 1.45fr)"),
		gap("var(--space-5)"),
		alignItems("stretch"),
		width("100%"),
	)
	ruleMedia("(max-width: 900px)", ".dash-hero-grid",
		gridTemplateColumns("1fr"),
	)
	rule(".home-hero.home-hero--summary .home-hero-main",
		display("flex"),
		flexDirection("column"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
		margin("0"),
		padding("var(--space-4) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border(hairSoft),
		background("color-mix(in srgb, var(--bg) 48%, var(--bg-elev))"),
		gridColumn("auto"),
		gridRow("auto"),
		transition("border-color var(--motion-fast) var(--ease-standard), background-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".home-hero.home-hero--summary .home-hero-main.is-clickable",
		cursor("pointer"),
	)
	rule(".home-hero.home-hero--summary .home-hero-main.is-clickable:hover",
		borderColor("color-mix(in srgb, var(--accent) 42%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 4%, var(--bg-elev))"),
	)
	rule(".dash-hero-nw-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
	)
	rule(".dash-hero-drill",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--accent)"),
		opacity("0.85"),
	)
	rule(".home-hero.home-hero--summary .home-hero-nw-fig",
		fontSize("var(--font-size-hero)"),
		lineHeight("1.1"),
		fontVariantNumeric("tabular-nums"),
		margin("var(--space-1) 0 0"),
	)
	rule(".home-hero.home-hero--summary .home-hero-delta",
		display("inline-flex"),
		alignItems("center"),
		marginTop("var(--space-1)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		fontVariantNumeric("tabular-nums"),
	)

	// Right column: 2x2 clickable period KPI cards.
	rule(".dash-hero-kpis-wrap",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		minWidth("0"),
	)
	rule(".dash-hero-kpis",
		display("grid"),
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		gap("var(--space-3)"),
		flex("1 1 auto"),
	)
	rule(".dash-hero-kpi",
		display("flex"),
		flexDirection("column"),
		justifyContent("space-between"),
		gap("var(--space-1)"),
		textAlign("left"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border(hairSoft),
		background("color-mix(in srgb, var(--bg) 48%, var(--bg-elev))"),
		cursor("pointer"),
		minWidth("0"),
		transition("border-color var(--motion-fast) var(--ease-standard), background-color var(--motion-fast) var(--ease-standard), transform var(--motion-fast) var(--ease-standard)"),
	)
	rule(".dash-hero-kpi:hover",
		borderColor("color-mix(in srgb, var(--accent) 42%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 4%, var(--bg-elev))"),
		transform("translateY(-1px)"),
	)
	rule(".dash-hero-kpi-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text-dim)"),
	)
	rule(".dash-hero-kpi-value",
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		lineHeight("1.2"),
	)

	// Integrated budget pace strip (when monthly budgets exist).
	rule(".home-hero.home-hero--summary .home-hero-stats-block.home-hero-budget",
		display("grid"),
		gridTemplateColumns("minmax(13rem, 0.7fr) minmax(0, 1.6fr)"),
		gap("var(--space-5)"),
		alignItems("center"),
		alignSelf("stretch"),
		width("100%"),
		maxWidth("none"),
		padding("var(--space-4) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border(hairSoft),
		background("color-mix(in srgb, var(--bg) 45%, var(--bg-elev))"),
		margin("0"),
		gridColumn("auto"),
		gridRow("auto"),
	)
	ruleMedia("(max-width: 760px)", ".home-hero.home-hero--summary .home-hero-stats-block.home-hero-budget",
		gridTemplateColumns("1fr"),
	)
	rule(".home-hero.home-hero--summary .home-hero-quote",
		margin("0"),
		padding("0"),
		borderTop("none"),
		gridColumn("auto"),
	)

	// --- Banners (While you were away / Continue where you left off) ------------
	rule(".catchup-card, .resume-card",
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("var(--bg-card)"),
		padding("var(--space-4) var(--space-4)"),
	)

	// --- Bento Grid & Tiles (Built-in + Custom Widgets) -------------------------
	rule(".bento",
		gap(gapPanel),
	)
	rule(".bento > .w",
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("var(--bg-card)"),
		transition("border-color var(--motion-base) var(--ease-standard), box-shadow var(--motion-base) var(--ease-standard)"),
	)
	rule(".bento > .w:hover",
		borderColor("color-mix(in srgb, var(--accent) 30%, var(--border))"),
	)
	rule(".bento > .w .w-head",
		padding("var(--space-3) var(--space-4) var(--space-2)"),
	)
	rule(".bento > .w .w-title-link",
		transition("color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".bento > .w .w-title-link:hover",
		color("var(--accent)"),
	)
	rule(".bento > .w .w-body",
		padding("var(--space-1) var(--space-4) var(--space-4)"),
	)

	// --- Fix: Needs attention clean stacked groups (no stray HOUSEHOLD label) ---
	rule(".attention-groups",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".attn-group",
		display("grid"),
		gridTemplateColumns("5.5rem minmax(0, 1fr)"),
		alignItems("start"),
		gap("var(--space-3)"),
	)
	ruleMedia("(max-width: 640px)", ".attn-group",
		gridTemplateColumns("1fr"),
		gap("var(--space-1)"),
	)
	rule(".attn-group .attn-group-label",
		paddingTop("var(--space-2)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.06em"),
		textTransform("uppercase"),
		color("var(--text-dim)"),
	)
	rule(".attn-group .attention-chips",
		display("flex"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
	)

	// --- Fix: Monthly recap double-box & 3-card rhythm --------------------------
	rule(".bento > .w[data-widget=\"monthly-recap\"] .recap-card",
		border("none"),
		background("transparent"),
		padding("0"),
		boxShadow("none"),
	)
	rule(".bento > .w[data-widget=\"monthly-recap\"] .recap-grid",
		gap(gapItem),
	)
	rule(".bento > .w[data-widget=\"monthly-recap\"] .recap-stat",
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border(hairSoft),
		background("color-mix(in srgb, var(--bg) 48%, var(--bg-elev))"),
	)

	// --- Fix: Goals at a glance crisp proportions -------------------------------
	rule(".dash-goalstates",
		display("grid"),
		gridTemplateColumns("repeat(3, minmax(0, 1fr))"),
		gap(gapItem),
		height("100%"),
		alignItems("stretch"),
	)
	rule(".dash-goalstates .dgs-cell",
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border(hairSoft),
		background("color-mix(in srgb, var(--bg) 48%, var(--bg-elev))"),
		transition("border-color var(--motion-fast) var(--ease-standard), background-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".dash-goalstates .dgs-cell:hover",
		borderColor("color-mix(in srgb, var(--accent) 42%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 5%, var(--bg-elev))"),
	)
	rule(".dash-goalstates .dgs-n",
		fontSize("var(--font-size-2xl)"),
		lineHeight("1.15"),
		fontVariantNumeric("tabular-nums"),
	)

	// --- Fix: Freshness tile overflow (prevent clipped chips) -------------------
	rule(".bento > .w[data-widget=\"freshness\"] .w-body",
		overflowY("auto"),
	)

	// --- Cash forecast clean 3-column stat cards --------------------------------
	rule("[data-testid=\"dash-forecast\"] .dash-forecast-row",
		display("grid"),
		gridTemplateColumns("repeat(3, minmax(0, 1fr))"),
		gap(gapItem),
	)
	ruleMedia("(max-width: 640px)", "[data-testid=\"dash-forecast\"] .dash-forecast-row",
		gridTemplateColumns("1fr"),
	)
	rule("[data-testid=\"dash-forecast\"] .dash-forecast-stat",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		padding("var(--space-3) var(--space-3)"),
		borderRadius("var(--radius-lg)"),
		border(hairSoft),
		background("color-mix(in srgb, var(--bg) 48%, var(--bg-elev))"),
	)

	// --- Custom Page Live Components (Unified with Dashboard) -------------------
	rule(".cp-component-body",
		height("100%"),
		minWidth("0"),
	)
	rule(".cp-component-body > .w",
		border("none"),
		background("transparent"),
		boxShadow("none"),
		padding("0"),
		height("100%"),
	)
	rule(".cp-component-body > .w > .w-head",
		display("none"),
	)
	rule(".cp-component-body > .w > .w-body",
		padding("0"),
	)
	rule(".cp-title-link",
		color("inherit"),
		textDecoration("none"),
		transition("color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".cp-title-link:hover",
		color("var(--accent)"),
	)
	rule(".cp-scope-pill",
		marginLeft("var(--space-2)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		border(hairSoft),
		background("color-mix(in srgb, var(--bg) 55%, var(--bg-elev))"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text-dim)"),
		whiteSpace("nowrap"),
	)
}
