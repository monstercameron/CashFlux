// SPDX-License-Identifier: MIT

package styles

// registerReportsPolish styles the redesigned Reports hub (/reports/summary and
// /reports/full): URL-driven sliding TabStrip header, carded editorial Hero with
// tone-accented verdict & interactive provenance KPI cards, aligned Window &
// Comparison command bar, balanced 2-column executive Summary with full-width
// Core trends, tokenized Full-report toolbar card, elevated verdict-spine
// chapter cards, and refined sticky jump index. Canonical theme & motion tokens
// only (zero hardcoded hex colors).
func registerReportsPolish() {
	// --- Outer page rhythm ---------------------------------------------------
	rule(".rpta",
		gap("var(--gap-panel)"),
		paddingBottom("var(--space-7)"),
	)
	rule(".rpta .card",
		marginBottom("0"),
	)

	// --- Hub header: sliding TabStrip + concise one-line job caption ----------
	rule(".rpta-hub-header",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".rpta-tab-job",
		margin("0"),
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
		lineHeight("1.45"),
	)

	// --- Carded editorial masthead hero (aligned with ui.StatusHero grammar) --
	rule(".rpta-masthead",
		position("relative"),
		gap("var(--space-4)"),
		padding("var(--space-5) var(--space-5) var(--space-5)"),
		border("var(--border-hairline)"),
		borderLeft("3px solid var(--rpta-hero-accent, var(--accent))"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-card)"),
		transition("var(--card-transition)"),
	)
	rule(".rpta-hero-positive",
		customProp("--rpta-hero-accent", "var(--up)"),
	)
	rule(".rpta-hero-attention",
		customProp("--rpta-hero-accent", "var(--warn)"),
	)
	rule(".rpta-hero-danger",
		customProp("--rpta-hero-accent", "var(--down)"),
	)
	rule(".rpta-hero-neutral",
		customProp("--rpta-hero-accent", "var(--border)"),
	)
	rule(".rpta-hero-top",
		display("flex"),
		alignItems("flex-start"),
		justifyContent("space-between"),
		gap("var(--space-4)"),
		flexWrap("wrap"),
	)
	rule(".rpta-hero-heading",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		minWidth("0"),
		flex("1 1 20rem"),
	)
	rule(".rpta-hero-badges",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		flexWrap("wrap"),
	)
	rule(".rpta-hero-score-pill",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-1) var(--space-3)"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		color("var(--rpta-hero-accent, var(--accent))"),
		border("1px solid color-mix(in srgb, var(--rpta-hero-accent, var(--accent)) 36%, transparent)"),
		background("color-mix(in srgb, var(--rpta-hero-accent, var(--accent)) 12%, transparent)"),
	)
	rule(".rpta-title",
		fontSize("var(--font-size-hero)"),
		lineHeight("1.12"),
		letterSpacing("-0.015em"),
	)
	rule(".rpta-verdict",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
	)
	rule(".rpta-verdict-line",
		fontSize("var(--font-size-md)"),
		lineHeight("1.45"),
		color("var(--text-dim)"),
		maxWidth("46rem"),
	)
	rule(".rpta-hero-meta-row",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		flexWrap("wrap"),
	)
	rule(".rpta-partial-chip",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-1) var(--space-3)"),
		borderRadius("var(--radius-pill)"),
		border("1px solid color-mix(in srgb, var(--warn) 35%, var(--border))"),
		background("color-mix(in srgb, var(--warn) 10%, transparent)"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-xs)"),
		lineHeight("1.35"),
	)
	rule(".rpta-prov-tip",
		marginLeft("auto"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
	)

	// --- Interactive 4-column provenance KPI cards inside hero ----------------
	rule(".rpta-figs",
		display("grid"),
		gridTemplateColumns("repeat(4, minmax(0, 1fr))"),
		gap("var(--gap-item)"),
		marginTop("var(--space-1)"),
		paddingTop("var(--space-4)"),
		borderTop("1px solid color-mix(in srgb, var(--border) 75%, transparent)"),
	)
	rule(".rpta-fig",
		display("flex"),
		flexDirection("column"),
		alignItems("flex-start"),
		textAlign("left"),
		gap("var(--space-1)"),
		padding("var(--space-3) var(--space-4)"),
		border("var(--border-hairline)"),
		borderLeft("var(--border-hairline)"),
		borderRadius("var(--radius)"),
		background("color-mix(in srgb, var(--bg-elev) 48%, var(--bg-card))"),
		transition("var(--card-transition)"),
	)
	rule(".rpta-fig:hover",
		borderColor("color-mix(in srgb, var(--accent) 40%, var(--border))"),
		background("color-mix(in srgb, var(--bg-elev) 72%, var(--bg-card))"),
	)
	rule(".rpta-fig-v",
		fontSize("var(--font-size-xl)"),
	)
	rule(".rpta-fig-spark",
		width("100%"),
		marginTop("var(--space-1)"),
		opacity("0.9"),
	)
	rule(".rpta-fig-spark svg",
		width("100%"),
		height("1.5rem"),
		color("var(--accent)"),
	)
	ruleContentMax(860, ".rpta-figs",
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
	)
	ruleMedia("(max-width: 560px)", ".rpta-figs",
		gridTemplateColumns("1fr"),
	)

	// --- Compact Window & Comparison command bar card -------------------------
	rule(".rpta-controls-card",
		padding("var(--space-4) var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-card)"),
	)
	rule(".rpta-controls-card .rpta-range",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
		margin("0"),
	)
	rule(".rpta-controls-card .rpta-range-row",
		display("grid"),
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		gap("var(--space-3)"),
		alignItems("end"),
	)
	ruleMedia("(max-width: 600px)", ".rpta-controls-card .rpta-range-row",
		gridTemplateColumns("1fr"),
	)
	rule(".rpta-controls-card .rpta-range-ctrl",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
	)
	rule(".rpta-range-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		textTransform("uppercase"),
		letterSpacing("0.05em"),
		color("var(--text-dim)"),
	)
	rule(".rpta-controls-card .rpta-range-ctrl .field",
		width("100%"),
		minWidth("0"),
	)
	rule(".rpta-controls-card .rpta-range-custom",
		gridColumn("1 / -1"),
		display("grid"),
		gridTemplateColumns("repeat(auto-fit, minmax(11rem, 1fr))"),
		gap("var(--gap-item)"),
		alignItems("end"),
		paddingTop("var(--space-3)"),
		borderTop("1px solid color-mix(in srgb, var(--border) 65%, transparent)"),
	)
	rule(".rpta-controls-card .rpta-range-hint",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		alignSelf("center"),
	)
	rule(".rpta-controls-card .rpta-range-resolved",
		margin("0"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		lineHeight("1.4"),
	)

	// --- Executive Summary: balanced 2-column insights + full-width trends ----
	rule(".rpta-summary",
		gap("var(--gap-panel)"),
	)
	rule(".rpta-sum-grid",
		gridTemplateColumns("minmax(0, 1.15fr) minmax(0, 1fr)"),
		gap("var(--gap-panel)"),
		alignItems("stretch"),
	)
	rule(".rpta-sum-main",
		gap("var(--gap-panel)"),
	)
	rule(".rpta-sum-col",
		padding("var(--space-4) var(--space-5)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-card)"),
		transition("var(--card-transition)"),
	)
	rule(".rpta-sum-col:hover",
		borderColor("color-mix(in srgb, var(--rpta-zone, var(--accent)) 38%, var(--border))"),
	)
	rule(".rpta-sum-col-title",
		fontSize("var(--font-size-xs)"),
		letterSpacing("0.09em"),
	)
	rule(".rpta-sum-trends-card",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
		padding("var(--space-4) var(--space-5)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-card)"),
	)
	rule(".rpta-sum-trends-head",
		display("flex"),
		alignItems("baseline"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
	)
	rule(".rpta-sum-trends-sub",
		margin("0"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".rpta-sum-trends",
		display("grid"),
		gridTemplateColumns("repeat(5, minmax(0, 1fr))"),
		gap("var(--gap-item)"),
	)
	rule(".rpta-sum-trend",
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius)"),
		background("color-mix(in srgb, var(--bg-elev) 48%, var(--bg-card))"),
		transition("var(--card-transition)"),
	)
	rule(".rpta-sum-trend:hover",
		borderColor("color-mix(in srgb, var(--accent) 36%, var(--border))"),
	)
	ruleContentMax(920, ".rpta-sum-trends",
		gridTemplateColumns("repeat(auto-fit, minmax(150px, 1fr))"),
	)
	rule(".rpta-sum-fulllink",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		width("100%"),
		padding("var(--space-4) var(--space-4)"),
		border("1px solid color-mix(in srgb, var(--accent) 34%, var(--border))"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--accent) 7%, var(--bg-card))"),
		color("var(--text)"),
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		cursor("pointer"),
		textAlign("left"),
		textDecoration("none"),
		transition("var(--card-transition)"),
	)
	rule(".rpta-sum-fulllink:hover",
		background("color-mix(in srgb, var(--accent) 13%, var(--bg-card))"),
		borderColor("var(--accent)"),
		textDecoration("none"),
	)
	rule(".rpta-sum-fulllink:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)
	rule(".rpta-sum-fulllink-arrow",
		color("var(--accent)"),
		fontWeight("var(--font-weight-semibold)"),
		transition("transform var(--reveal-duration) var(--reveal-var(--ease-standard))"),
	)
	rule(".rpta-sum-fulllink:hover .rpta-sum-fulllink-arrow",
		transform("translateX(3px)"),
	)

	// --- Full report: carded toolbar, refined sticky index, chapter cards -----
	rule(".rpta-full-stack",
		display("flex"),
		flexDirection("column"),
		gap("var(--gap-panel)"),
		width("100%"),
	)
	rule(".rpta-toolbar",
		padding("var(--space-3) var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-card)"),
		gap("var(--space-3)"),
	)
	rule(".rpta-index",
		padding("var(--space-2) var(--space-3)"),
		gap("var(--space-1)"),
		flexWrap("wrap"),
		overflowX("visible"),
		borderRadius("var(--radius-lg)"),
	)
	rule(".rpta-idx-item",
		padding("var(--space-1) var(--space-2)"),
		fontSize("var(--font-size-xs)"),
	)
	ruleMedia("(max-width: 720px)", ".rpta-index",
		flexWrap("nowrap"),
		overflowX("auto"),
		scrollbarWidth("none"),
	)
	rule(".rpta-index::-webkit-scrollbar",
		display("none"),
	)
	rule(".rpta-idx-item.is-current",
		background("color-mix(in srgb, var(--accent) 14%, transparent)"),
		color("var(--text)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".rpta-idx-item.is-current .rpta-idx-num",
		color("var(--accent)"),
	)
	rule(".rpta-idx-item:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)
	rule(".rpta-sec",
		padding("var(--space-5) var(--space-5)"),
		border("var(--border-hairline)"),
		borderLeft("3px solid var(--rpta-zone)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-card)"),
		transition("var(--card-transition)"),
	)
	rule(".rpta-sec:hover",
		borderColor("color-mix(in srgb, var(--rpta-zone) 35%, var(--border))"),
	)
	rule(".rpta-plan-item",
		borderRadius("var(--radius)"),
		transition("var(--card-transition)"),
	)
	rule(".rpta-plan-item:hover",
		borderColor("color-mix(in srgb, var(--accent) 48%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 8%, transparent)"),
	)

	// --- 03 · The year in motion: rhythm band + balanced 2x2 trend cards ------
	rule(".rpta-table-wrap",
		width("100%"),
		overflowX("auto"),
	)
	rule(".rpta-motion-rhythm",
		display("grid"),
		gridTemplateColumns("minmax(0, 1fr) minmax(0, 1.35fr)"),
		gap("var(--gap-panel)"),
		alignItems("stretch"),
		marginTop("var(--space-2)"),
	)
	ruleMedia("(max-width: 780px)", ".rpta-motion-rhythm",
		gridTemplateColumns("1fr"),
	)
	rule(".rpta-rhythm-card, .rpta-weekday",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
		margin("0"),
		padding("var(--space-4) var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius)"),
		background("color-mix(in srgb, var(--bg-elev) 48%, var(--bg-card))"),
		minWidth("0"),
		transition("var(--card-transition)"),
	)
	rule(".rpta-rhythm-card:hover, .rpta-weekday:hover",
		borderColor("color-mix(in srgb, var(--accent) 34%, var(--border))"),
	)
	rule(".rpta-rhythm-list",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
		flex("1 1 auto"),
		justifyContent("center"),
	)
	rule(".rpta-rhythm-item",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		paddingLeft("var(--space-3)"),
		borderLeft("2px solid color-mix(in srgb, var(--accent) 45%, var(--border))"),
	)
	rule(".rpta-rhythm-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.07em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
	)
	rule(".rpta-rhythm-text",
		margin("0"),
		fontSize("var(--font-size-sm)"),
		lineHeight("1.45"),
		color("var(--text)"),
	)
	rule(".rpta-wd-peak-tag",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		color("var(--warn)"),
		whiteSpace("nowrap"),
	)
	rule(".rpta-weekday .rpta-chart-body",
		flex("1 1 auto"),
		alignItems("stretch"),
		gap("var(--space-3)"),
	)
	rule(".rpta-weekday .rpta-yaxis-wd",
		height("96px"),
		paddingBottom("0"),
	)
	rule(".rpta-weekday .rpta-wd-bars",
		flex("1 1 auto"),
		maxWidth("none"),
		gap("var(--space-3)"),
		width("100%"),
	)
	rule(".rpta-weekday .rpta-wd-col",
		gap("var(--space-2)"),
		minWidth("0"),
	)
	rule(".rpta-weekday .rpta-wd-track",
		height("96px"),
		padding("0 var(--space-1)"),
		borderBottom("1px solid color-mix(in srgb, var(--border) 75%, transparent)"),
	)
	rule(".rpta-weekday .rpta-wd-fill",
		borderRadius("var(--radius-sm) var(--radius-sm) 0 0"),
		background("color-mix(in srgb, var(--accent) 52%, transparent)"),
		transition("height var(--reveal-duration) var(--reveal-var(--ease-standard)), background-color var(--motion-fast, var(--motion-fast)) var(--ease-standard)"),
	)
	rule(".rpta-weekday .rpta-wd-peak",
		background("var(--warn)"),
	)
	rule(".rpta-weekday .rpta-wd-day",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text-dim)"),
	)
	rule(".rpta-weekday .rpta-wd-day.is-peak",
		color("var(--warn)"),
		fontWeight("var(--font-weight-semibold)"),
	)

	// Balanced 2x2 trend chart cards with uniform headers & aligned 148px plots.
	rule(".rpta-charts3",
		display("grid"),
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		gap("var(--gap-panel)"),
		marginTop("var(--space-1)"),
	)
	ruleMedia("(max-width: 780px)", ".rpta-charts3",
		gridTemplateColumns("1fr"),
	)
	rule(".rpta-chart",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
		padding("var(--space-4) var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius)"),
		background("color-mix(in srgb, var(--bg-elev) 48%, var(--bg-card))"),
		minWidth("0"),
		transition("var(--card-transition)"),
	)
	rule(".rpta-chart:hover",
		borderColor("color-mix(in srgb, var(--accent) 36%, var(--border))"),
	)
	rule(".rpta-chart-head",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".rpta-chart-head .rpta-subrow",
		marginTop("0"),
	)
	rule(".rpta-chart-meta",
		display("flex"),
		alignItems("baseline"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
		minHeight("1.75rem"),
	)
	rule(".rpta-chart-val",
		fontSize("var(--font-size-xl)"),
		lineHeight("1.15"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		color("var(--text)"),
	)
	rule(".rpta-chart-note",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		lineHeight("1.35"),
	)
	rule(".rpta-chart .rpta-yaxis",
		height("148px"),
		minWidth("3.2rem"),
	)
	rule(".rpta-chart .rpta-chart-plot svg",
		height("148px"),
		display("block"),
	)
	rule(".rpta-chart .rpta-chart-legend",
		marginTop("auto"),
		paddingTop("var(--space-2)"),
		borderTop("1px solid color-mix(in srgb, var(--border) 60%, transparent)"),
	)

	// --- Shared inset cards, summary bars & table legibility across panels ---
	rule(".rpta-inset-card",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
		padding("var(--space-4) var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius)"),
		background("color-mix(in srgb, var(--bg-elev) 48%, var(--bg-card))"),
		minWidth("0"),
		transition("var(--card-transition)"),
	)
	rule(".rpta-inset-card:hover",
		borderColor("color-mix(in srgb, var(--accent) 34%, var(--border))"),
	)
	rule(".rpta-inset-card .rpta-subrow",
		marginTop("0"),
		paddingBottom("var(--space-2)"),
		borderBottom("1px solid color-mix(in srgb, var(--border) 68%, transparent)"),
		flexWrap("wrap"),
	)
	rule(".rpta-card-note",
		margin("0"),
		fontSize("var(--font-size-xs)"),
		lineHeight("1.45"),
	)
	rule(".rpta-sec-summary-bar",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
		padding("var(--space-3) var(--space-4)"),
		border("1px solid color-mix(in srgb, var(--border) 80%, transparent)"),
		borderRadius("var(--radius)"),
		background("color-mix(in srgb, var(--bg-elev) 36%, var(--bg-card))"),
	)
	rule(".rpta-sec-summary-bar p",
		margin("0"),
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
	)
	rule(".rpta-sec-summary-bar .rpta-drill",
		fontWeight("var(--font-weight-semibold)"),
	)

	// Unified table legibility across every report chapter.
	rule(".rpta-table th",
		padding("var(--space-2) var(--space-3)"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-xs)"),
		borderBottom("var(--border-hairline)"),
	)
	rule(".rpta-table td",
		padding("var(--space-3) var(--space-3)"),
		borderBottom("1px solid color-mix(in srgb, var(--border) 60%, transparent)"),
	)
	rule(".rpta-table th:first-child, .rpta-table td:first-child",
		paddingLeft("var(--space-1)"),
	)
	rule(".rpta-table th:last-child, .rpta-table td:last-child",
		paddingRight("var(--space-1)"),
	)
	rule(".rpta-table tbody tr:last-child td",
		borderBottom("0"),
	)
	rule(".rpta-table tbody tr:hover td",
		background("color-mix(in srgb, var(--hover) 70%, transparent)"),
	)

	// --- 00 · Where you stand: three framed vitals cards ---------------------
	rule(".rpta-vitals",
		display("grid"),
		gridTemplateColumns("repeat(3, minmax(0, 1fr))"),
		gap("var(--space-4)"),
		alignItems("stretch"),
	)
	ruleMedia("(max-width: 860px)", ".rpta-vitals",
		gridTemplateColumns("1fr"),
	)
	rule(".rpta-vit-col",
		display("flex"),
		flexDirection("column"),
		gap("0"),
		padding("var(--space-4) var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius)"),
		background("color-mix(in srgb, var(--bg-elev) 48%, var(--bg-card))"),
		minWidth("0"),
		transition("var(--card-transition)"),
	)
	rule(".rpta-vit-col:hover",
		borderColor("color-mix(in srgb, var(--accent) 34%, var(--border))"),
	)
	rule(".rpta-vit-head",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.1em"),
		color("var(--text-dim)"),
		paddingBottom("var(--space-3)"),
		marginBottom("var(--space-1)"),
		borderBottom("var(--border-hairline)"),
	)
	rule(".rpta-vital",
		padding("var(--space-3) 0"),
		gap("var(--space-1)"),
		borderBottom("1px solid color-mix(in srgb, var(--border) 55%, transparent)"),
	)
	rule(".rpta-vital:last-child",
		borderBottom("0"),
		paddingBottom("var(--space-1)"),
	)
	rule(".rpta-vital-k",
		fontSize("var(--font-size-xs)"),
		letterSpacing("0.06em"),
		color("var(--text-dim)"),
	)
	rule(".rpta-vital-v",
		fontSize("var(--font-size-xl)"),
	)
	rule(".rpta-vital-r",
		fontSize("var(--font-size-xs)"),
		lineHeight("1.45"),
		color("var(--text-dim)"),
		maxWidth("none"),
	)
	rule(".rpta-vital-meter",
		height("6px"),
		maxWidth("100%"),
		margin("var(--space-2) 0 var(--space-1)"),
		background("color-mix(in srgb, var(--text) 10%, transparent)"),
	)
	rule(".rpta-vital-tick",
		top("-3px"),
		bottom("-3px"),
		width("2px"),
		background("var(--text)"),
		opacity("0.75"),
	)
	rule(".rpta-vitals-basis",
		margin("var(--space-1) 0 0"),
		fontSize("var(--font-size-xs)"),
	)

	// --- 01 · What's strong & factor meters ----------------------------------
	rule(".rpta-fact",
		padding("var(--space-3) 0"),
		gap("var(--space-4)"),
		borderBottom("1px solid color-mix(in srgb, var(--border) 60%, transparent)"),
	)
	rule(".rpta-fact-bar",
		height("10px"),
		background("color-mix(in srgb, var(--text) 10%, transparent)"),
	)
	rule(".rpta-fact-score",
		fontSize("var(--font-size-md)"),
	)
	rule(".rpta-wins-card",
		borderColor("color-mix(in srgb, var(--up) 30%, var(--border))"),
		background("color-mix(in srgb, var(--up) 5%, var(--bg-card))"),
	)
	rule(".rpta-wins",
		gap("var(--space-2)"),
	)
	rule(".rpta-win",
		padding("var(--space-2) var(--space-3)"),
		fontSize("var(--font-size-sm)"),
		background("color-mix(in srgb, var(--up) 10%, var(--bg-card))"),
	)

	// --- 02 · Money flow: framed Sankey + full-width per-$100 card -----------
	rule(".rpta-sankey",
		gap("var(--space-4)"),
		overflowX("auto"),
	)
	rule(".rpta-sankey .rpta-flow-key",
		marginTop("0"),
		paddingTop("var(--space-3)"),
		borderTop("1px solid color-mix(in srgb, var(--border) 65%, transparent)"),
	)
	rule(".rpta-flow-svg text",
		prop("stroke", "var(--bg-card)"),
	)
	rule(".rpta-flow-side",
		maxWidth("none"),
		width("100%"),
		gap("var(--space-3)"),
	)

	// --- 04 · Categories reviewed: callout, framed histograms, fold card -----
	rule(".rpta-narrative",
		maxWidth("none"),
		padding("var(--space-4) var(--space-4)"),
		border("1px solid color-mix(in srgb, var(--accent) 26%, var(--border))"),
		borderLeft("3px solid var(--accent)"),
		borderRadius("var(--radius)"),
		background("color-mix(in srgb, var(--accent) 5%, var(--bg-card))"),
		fontSize("var(--font-size-lg)"),
		lineHeight("1.55"),
	)
	rule(".rpta-hist-card .rpta-hist",
		marginTop("0"),
		gap("var(--space-1)"),
	)
	rule(".rpta-hist-card .rpta-hist-scale",
		fontStyle("normal"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".rpta-hist-row",
		prop("grid-template-columns", "minmax(11rem, 16rem) 1fr 6.75rem 4.75rem 5.5rem"),
		padding("var(--space-2) var(--space-2)"),
		borderRadius("var(--radius-sm)"),
	)
	ruleMedia("(max-width: 720px)", ".rpta-hist-row",
		prop("grid-template-columns", "minmax(7.5rem, 1fr) 1fr 5.5rem 3.8rem"),
	)
	ruleMedia("(max-width: 720px)", ".rpta-hist-meta",
		display("none"),
	)
	rule(".rpta-hist-track",
		height("12px"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--text) 9%, transparent)"),
	)
	rule(".rpta-hist-fill",
		borderRadius("var(--radius-pill)"),
		opacity("0.9"),
	)
	rule(".rpta-hist-amt",
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".rpta-hist-delta",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".rpta-hist-meta",
		fontSize("var(--font-size-xs)"),
	)
	rule(".rpta-tag-note",
		margin("var(--space-1) 0 0"),
		fontSize("var(--font-size-xs)"),
		lineHeight("1.45"),
	)
	rule(".rpta-fold-card",
		padding("var(--space-3) var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius)"),
		background("color-mix(in srgb, var(--bg-elev) 36%, var(--bg-card))"),
	)
	rule(".rpta-fold-card > summary",
		padding("var(--space-1) 0"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".rpta-fold-card[open] > summary",
		marginBottom("var(--space-3)"),
		paddingBottom("var(--space-2)"),
		borderBottom("1px solid color-mix(in srgb, var(--border) 68%, transparent)"),
	)

	// --- 05 · Where it actually goes: two-column inset list cards ------------
	rule(".rpta-cols2",
		display("grid"),
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		gap("var(--space-4)"),
		alignItems("start"),
	)
	ruleMedia("(max-width: 820px)", ".rpta-cols2",
		gridTemplateColumns("1fr"),
	)
	rule(".rpta-col",
		gap("var(--space-4)"),
	)
	rule(".rpta-list-card .rows",
		display("flex"),
		flexDirection("column"),
		gap("0"),
	)
	rule(".rpta-list-card .row",
		padding("var(--space-2) var(--space-2)"),
		borderBottom("1px solid color-mix(in srgb, var(--border) 55%, transparent)"),
		borderRadius("var(--radius-sm)"),
		transition("background-color var(--motion-fast, var(--motion-fast)) var(--ease-standard)"),
	)
	rule(".rpta-list-card .row:last-child",
		borderBottom("0"),
	)
	rule(".rpta-list-card .row:hover",
		background("color-mix(in srgb, var(--hover) 70%, transparent)"),
	)

	// --- 06 · Goal progress: framed goal cards with bold tracks --------------
	rule(".rpta-goal-rows",
		marginTop("0"),
		gap("var(--space-3)"),
	)
	rule(".rpta-goal-row",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		padding("var(--space-4) var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius)"),
		background("color-mix(in srgb, var(--bg-elev) 48%, var(--bg-card))"),
		transition("var(--card-transition)"),
	)
	rule(".rpta-goal-row:hover",
		borderColor("color-mix(in srgb, var(--accent) 34%, var(--border))"),
	)
	rule(".rpta-goal-name",
		fontSize("var(--font-size-lg)"),
		color("var(--text)"),
	)
	rule(".rpta-goal-fig",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".rpta-goal-track",
		height("10px"),
		marginTop("0"),
		background("color-mix(in srgb, var(--text) 10%, transparent)"),
	)

	// --- 07 · Budget adherence: edge-aligned 12-month cells & bars -----------
	rule(".rpta-bud-card .rpta-bud-rows",
		marginTop("0"),
		gap("0"),
	)
	rule(".rpta-bud-row",
		prop("grid-template-columns", "minmax(11rem, 16rem) minmax(0, 1fr) minmax(8.5rem, 9.5rem)"),
		gap("var(--space-4)"),
		padding("var(--space-2) var(--space-1)"),
		borderBottom("1px solid color-mix(in srgb, var(--border) 55%, transparent)"),
	)
	ruleMedia("(max-width: 760px)", ".rpta-bud-row",
		prop("grid-template-columns", "minmax(8rem, 11rem) minmax(0, 1fr) minmax(6.5rem, auto)"),
		gap("var(--space-3)"),
	)
	rule(".rpta-bud-row:last-child",
		borderBottom("0"),
	)
	rule(".rpta-bud-row.rpta-bud-header",
		paddingTop("0"),
		paddingBottom("var(--space-2)"),
		borderBottom("var(--border-hairline)"),
	)
	rule(".rpta-bud-name",
		fontWeight("var(--font-weight-medium)"),
		color("var(--text)"),
		lineHeight("1.35"),
	)
	rule(".rpta-bud-cells",
		display("grid"),
		gridTemplateColumns("repeat(12, minmax(0, 1fr))"),
		gap("var(--space-1)"),
		width("100%"),
	)
	rule(".rpta-bud-cell",
		maxWidth("none"),
		width("100%"),
		height("18px"),
		borderRadius("var(--radius-sm)"),
	)
	rule(".rpta-bud-mon",
		height("auto"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".rpta-bud-verdict",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".rpta-bud-card .rpta-flow-key",
		marginTop("0"),
		paddingTop("var(--space-3)"),
		borderTop("1px solid color-mix(in srgb, var(--border) 65%, transparent)"),
	)

	// --- 08 · Watch list: balanced 2-column card grid ------------------------
	rule(".rpta-watch-grid",
		display("grid"),
		gridTemplateColumns("repeat(auto-fit, minmax(22rem, 1fr))"),
		gap("var(--space-4)"),
		alignItems("stretch"),
	)
	rule(".rpta-watch-list",
		display("flex"),
		flexDirection("column"),
		gap("0"),
	)
	rule(".rpta-watch-row",
		padding("var(--space-2) var(--space-1)"),
		gap("var(--space-3)"),
		borderBottom("1px solid color-mix(in srgb, var(--border) 55%, transparent)"),
	)
	rule(".rpta-watch-row:last-child",
		borderBottom("0"),
	)
	rule(".rpta-watch-delta",
		fontSize("var(--font-size-xs)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--warn) 14%, transparent)"),
		border("1px solid color-mix(in srgb, var(--warn) 34%, transparent)"),
	)
	rule(".rpta-watch-cadence",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		textTransform("uppercase"),
		letterSpacing("0.04em"),
		color("var(--text-dim)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		border("var(--border-hairline)"),
		background("color-mix(in srgb, var(--bg-elev) 60%, transparent)"),
		whiteSpace("nowrap"),
	)
	rule(".rpta-watch-amt",
		fontWeight("var(--font-weight-semibold)"),
	)

	// --- 09 · Problem spots: callout banners, compact fee badges, debt drag --
	rule(".rpta-prob-line",
		padding("var(--space-3) var(--space-4)"),
		border("1px solid color-mix(in srgb, var(--down) 32%, var(--border))"),
		borderLeft("3px solid var(--down)"),
		borderRadius("var(--radius)"),
		background("color-mix(in srgb, var(--down) 7%, var(--bg-card))"),
		fontSize("var(--font-size-sm)"),
		lineHeight("1.5"),
		color("var(--text)"),
	)
	rule(".rpta-cost-title",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		flexWrap("wrap"),
	)
	rule(".rpta-cost-kind",
		display("inline-flex"),
		alignItems("center"),
		width("fit-content"),
		alignSelf("flex-start"),
		marginRight("0"),
		fontSize("var(--font-size-xs)"),
		padding("var(--space-1) var(--space-2)"),
		border("1px solid color-mix(in srgb, var(--down) 34%, transparent)"),
		borderRadius("var(--radius-pill)"),
		textTransform("uppercase"),
	)
	rule(".rpta-bar-red",
		height("5px"),
		marginTop("var(--space-1)"),
		background("color-mix(in srgb, var(--text) 10%, transparent)"),
	)

	// --- 10 · The plan: balanced 2-column action cards -----------------------
	rule(".rpta-plan",
		display("grid"),
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		gap("var(--space-4)"),
		alignItems("stretch"),
	)
	ruleMedia("(max-width: 820px)", ".rpta-plan",
		gridTemplateColumns("1fr"),
	)
	rule(".rpta-plan-item",
		padding("var(--space-4) var(--space-4)"),
		gap("var(--space-4)"),
		border("1px solid color-mix(in srgb, var(--accent) 28%, var(--border))"),
		borderRadius("var(--radius)"),
		background("color-mix(in srgb, var(--bg-elev) 48%, var(--bg-card))"),
	)
	rule(".rpta-plan-n",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		width("2.15rem"),
		height("2.15rem"),
		borderRadius("var(--radius)"),
		background("color-mix(in srgb, var(--accent) 14%, transparent)"),
		border("1px solid color-mix(in srgb, var(--accent) 32%, transparent)"),
		fontSize("var(--font-size-lg)"),
	)
	rule(".rpta-plan-body",
		flex("1 1 auto"),
		gap("var(--space-2)"),
	)
	rule(".rpta-plan-action",
		fontSize("var(--font-size-lg)"),
		lineHeight("1.38"),
	)
	rule(".rpta-plan-detail",
		fontSize("var(--font-size-sm)"),
		lineHeight("1.45"),
	)
	rule(".rpta-plan-link",
		marginTop("auto"),
		paddingTop("var(--space-1)"),
		alignSelf("flex-start"),
	)

	// --- 11–13 · Commitments, Business & tax, Appendix, Methodology ----------
	rule(".tax-block.rpta-inset-card",
		marginTop("0"),
		gap("var(--space-3)"),
	)
	rule(".tax-block.rpta-inset-card .t-figure",
		margin("0"),
		fontSize("var(--font-size-xl)"),
		lineHeight("1.25"),
		color("var(--text)"),
	)
	rule(".tax-block.rpta-inset-card .t-body, .tax-block.rpta-inset-card .t-caption",
		margin("0"),
		lineHeight("1.45"),
	)
	rule(".tax-block.rpta-inset-card .stat-grid",
		display("grid"),
		gridTemplateColumns("repeat(4, minmax(0, 1fr))"),
		gap("var(--gap-item)"),
		margin("var(--space-1) 0"),
	)
	ruleMedia("(max-width: 780px)", ".tax-block.rpta-inset-card .stat-grid",
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
	)
	ruleMedia("(max-width: 480px)", ".tax-block.rpta-inset-card .stat-grid",
		gridTemplateColumns("1fr"),
	)
	rule(".tax-block.rpta-inset-card .stat",
		padding("var(--space-3) var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius)"),
		background("var(--bg-card)"),
	)
	rule(".tax-table",
		marginTop("0"),
		fontSize("var(--font-size-md)"),
	)
	rule(".tax-table th",
		padding("var(--space-2) var(--space-3)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.06em"),
		textTransform("uppercase"),
		color("var(--text-dim)"),
		borderBottom("var(--border-hairline)"),
	)
	rule(".tax-table td",
		padding("var(--space-3) var(--space-3)"),
		borderBottom("1px solid color-mix(in srgb, var(--border) 60%, transparent)"),
		verticalAlign("middle"),
	)
	rule(".tax-table th:first-child, .tax-table td:first-child",
		paddingLeft("var(--space-1)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".tax-table th:last-child, .tax-table td:last-child",
		paddingRight("var(--space-1)"),
	)
	rule(".tax-table tbody tr:last-child td",
		borderBottom("0"),
	)
	rule(".tax-table tbody tr:hover td",
		background("color-mix(in srgb, var(--hover) 70%, transparent)"),
	)
	rule(".tax-table-var th:nth-child(2), .tax-table-var td:nth-child(2), .tax-table-var th:nth-child(3), .tax-table-var td:nth-child(3), .tax-table-var th:nth-child(4), .tax-table-var td:nth-child(4)",
		textAlign("right"),
		whiteSpace("nowrap"),
	)
	rule(".tax-table-gains th:nth-child(3), .tax-table-gains td:nth-child(3), .tax-table-gains th:nth-child(4), .tax-table-gains td:nth-child(4), .tax-table-gains th:nth-child(5), .tax-table-gains td:nth-child(5)",
		textAlign("right"),
		whiteSpace("nowrap"),
	)
	rule(".tax-inputs",
		margin("var(--space-1) 0"),
		gap("var(--space-4)"),
	)
	rule(".rpta-appendix-fold",
		padding("var(--space-3) var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius)"),
		background("color-mix(in srgb, var(--bg-elev) 36%, var(--bg-card))"),
	)
	rule(".rpta-appendix-fold > summary",
		padding("var(--space-1) 0"),
		color("var(--text)"),
	)
	rule(".rpta-method",
		marginTop("var(--space-4)"),
		paddingTop("var(--space-3)"),
		borderTop("1px solid color-mix(in srgb, var(--border) 65%, transparent)"),
	)
	rule(".rpta-method-sum",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text-dim)"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".rpta-sum-fulllink-arrow",
		transition("none"),
	)
}
