// SPDX-License-Identifier: MIT

package styles

// registerReportsAnnual emits the Annual Review document (/reports redesign): a
// long, dense, single-column report that reads from strengths to problem spots
// to a plan. The signature element is the VERDICT SPINE — every section carries
// a left-edge tone (healthy green → neutral → watch amber → problem red →
// accent-toned plan) so the healthy→unhealthy narrative is literally the page's
// structure. Serif display for verdicts/figures, hairline-ruled tables with
// tabular numerals for the dense data. Theme tokens throughout.
func registerReportsAnnual() {
	// Zone tones, resolved once as CSS vars per section.
	rawBlock(`.rpta-z-up{--rpta-zone:var(--up)}
.rpta-z-neutral{--rpta-zone:var(--border)}
.rpta-z-warn{--rpta-zone:var(--warn)}
.rpta-z-down{--rpta-zone:var(--down)}
.rpta-z-plan{--rpta-zone:var(--accent)}
.rpta-z-dim{--rpta-zone:var(--border-subtle,var(--border))}
.rpta-tone-up{color:var(--up)}
.rpta-tone-warn{color:var(--warn)}
.rpta-tone-down{color:var(--down)}
.rpta-fill-up{background:var(--up)}
.rpta-fill-warn{background:var(--warn)}
.rpta-fill-down{background:var(--down)}
.rpta-dot-up{background:var(--up)}
.rpta-dot-neutral{background:var(--text-faint)}
.rpta-dot-warn{background:var(--warn)}
.rpta-dot-down{background:var(--down)}
.rpta-dot-plan{background:var(--accent)}`)

	// The document column: fills the content area, generous vertical rhythm.
	rule(".rpta",
		display("flex"),
		flexDirection("column"),
		gap("2.5rem"),
		width("100%"),
		paddingBottom("4rem"),
	)
	rule(".rpta-muted",
		color("var(--text-dim)"),
	)

	// ── Masthead ─────────────────────────────────────────────────────────────
	rule(".rpta-masthead",
		display("flex"),
		flexDirection("column"),
		gap("0.9rem"),
		padding("1.5rem 0 1.75rem"),
		borderBottom("1px solid var(--border)"),
	)
	rule(".rpta-eyebrow",
		margin("0"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.14em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
	)
	rule(".rpta-title",
		margin("0"),
		fontSize("var(--font-size-hero)"),
		lineHeight("1.1"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".rpta-verdict",
		display("flex"),
		alignItems("baseline"),
		gap("0.9rem"),
		flexWrap("wrap"),
	)
	rule(".rpta-verdict-score",
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		whiteSpace("nowrap"),
	)
	rule(".rpta-verdict-line",
		fontSize("var(--font-size-lg)"),
		color("var(--text-dim)"),
		maxWidth("48rem"),
	)
	rule(".rpta-figs",
		display("grid"),
		gridTemplateColumns("repeat(auto-fit, minmax(170px, 1fr))"),
		gap("1.25rem"),
		marginTop("0.5rem"),
	)
	rule(".rpta-fig",
		display("flex"),
		flexDirection("column"),
		gap("0.2rem"),
		paddingLeft("0.85rem"),
		borderLeft("2px solid var(--border)"),
	)
	rule(".rpta-fig-k",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.08em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
	)
	rule(".rpta-fig-v",
		fontSize("var(--font-size-2xl)"),
		lineHeight("1.1"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		color("var(--text)"),
	)
	rule(".rpta-fig-sub",
		fontSize("var(--font-size-xs)"),
	)

	// ── Toolbar (tabless) ────────────────────────────────────────────────────
	rule(".rpta-toolbar",
		display("flex"),
		flexDirection("column"),
		gap("0.6rem"),
	)
	rule(".rpta-toolbar-row",
		display("flex"),
		alignItems("center"),
		gap("0.5rem"),
		flexWrap("wrap"),
	)

	// ── Sticky jump index ────────────────────────────────────────────────────
	rule(".rpta-index",
		position("sticky"),
		top("var(--topbar-h, 3.5rem)"),
		zIndex("5"),
		display("flex"),
		alignItems("center"),
		gap("0.25rem"),
		flexWrap("wrap"),
		padding("0.5rem 0.6rem"),
		border("1px solid var(--border)"),
		borderRadius("var(--radius-lg)"),
		// Opaque shelf (UI/UX task #9): at 92% + blur, section content scrolling
		// beneath (Sankey ribbon labels) read straight through the bar as a
		// double-exposure. Solid card surface + a soft drop shadow keeps the
		// floating look while nothing bleeds through.
		background("var(--bg-card)"),
		boxShadow("var(--shadow-1)"),
	)
	rule(".rpta-idx-item",
		display("inline-flex"),
		alignItems("center"),
		gap("0.35rem"),
		padding("0.25rem 0.55rem"),
		border("none"),
		background("transparent"),
		fontFamily("inherit"),
		cursor("pointer"),
		borderRadius("var(--radius-pill)"),
		color("var(--text-dim)"),
		textDecoration("none"),
		fontSize("var(--font-size-xs)"),
		whiteSpace("nowrap"),
		transition("background 0.12s ease, color 0.12s ease"),
	)
	rule(".rpta-idx-item:hover",
		background("var(--hover)"),
		color("var(--text)"),
	)
	rule(".rpta-idx-dot",
		width("7px"),
		height("7px"),
		borderRadius("var(--radius-pill)"),
		flexShrink("0"),
	)
	rule(".rpta-idx-num",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text-faint)"),
		fontVariantNumeric("tabular-nums"),
	)
	// 2026-07-18: a section index that shows only "00–10" makes the reader memorize
	// which number is which section — bare numbers are not navigation. Under 1280px
	// the index becomes ONE non-wrapping row that scrolls horizontally, and the
	// section NAMES stay visible in it (a named, scrollable table of contents) rather
	// than yielding to dot+number. Only true mobile (<=640px), where a row of long
	// names would scroll a long way, falls back to the compact dot+number with the
	// name preserved in each item's title tooltip.
	ruleContentMax(1280-railCollapsedPx, ".rpta-index",
		flexWrap("nowrap"),
		overflowX("auto"),
	)
	ruleMedia("(max-width: 640px)", ".rpta-idx-label",
		display("none"),
	)

	// ── Sections: the verdict spine ──────────────────────────────────────────
	rule(".rpta-sec",
		borderLeft("3px solid var(--rpta-zone)"),
		paddingLeft("1.4rem"),
		prop("scroll-margin-top", "8.5rem"),
	)
	rule(".rpta-sec-head",
		display("flex"),
		alignItems("flex-start"),
		justifyContent("space-between"),
		gap("1rem"),
		marginBottom("1.1rem"),
	)
	rule(".rpta-sec-title-wrap",
		display("flex"),
		alignItems("baseline"),
		gap("0.85rem"),
	)
	rule(".rpta-sec-num",
		fontSize("var(--font-size-hero)"),
		lineHeight("1"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--rpta-zone)"),
		fontVariantNumeric("tabular-nums"),
		opacity("0.85"),
	)
	rule(".rpta-z-neutral .rpta-sec-num, .rpta-z-dim .rpta-sec-num",
		color("var(--text-faint)"),
	)
	rule(".rpta-sec-title",
		margin("0"),
		fontSize("var(--font-size-2xl)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".rpta-sec-sub",
		margin("0.2rem 0 0"),
		fontSize("var(--font-size-md)"),
		color("var(--text-dim)"),
		maxWidth("46rem"),
	)
	rule(".rpta-sec-body",
		display("flex"),
		flexDirection("column"),
		gap("1rem"),
	)
	rule(".rpta-subrow",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("0.75rem"),
		marginTop("0.4rem"),
	)
	rule(".rpta-subhead",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.1em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
	)
	rule(".rpta-drill",
		fontSize("var(--font-size-sm)"),
		color("var(--accent)"),
		textDecoration("none"),
		whiteSpace("nowrap"),
	)
	rule(".rpta-drill:hover",
		textDecoration("underline"),
	)

	// ── Health factor rows ───────────────────────────────────────────────────
	rule(".rpta-facts",
		display("flex"),
		flexDirection("column"),
	)
	rule(".rpta-fact",
		display("grid"),
		gridTemplateColumns("minmax(140px, 1.2fr) minmax(70px, auto) 2fr 2.5rem"),
		alignItems("center"),
		gap("0.9rem"),
		padding("0.5rem 0"),
		borderBottom("1px solid var(--border-subtle, var(--border))"),
	)
	rule(".rpta-fact:last-child", borderBottom("0"))
	rule(".rpta-fact-name",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	// "Household-wide" tag on sections that deliberately ignore an active
	// report scope — same quiet dashed-pill language as the partial chip.
	rule(".rpta-hh-chip",
		display("inline-flex"),
		alignItems("center"),
		padding("0.1rem 0.55rem"),
		borderRadius("var(--radius-pill)"),
		border("1px dashed var(--border)"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		whiteSpace("nowrap"),
		cursor("help"),
	)
	rule(".rpta-fact-win",
		fontWeight("var(--font-weight-regular)"),
		fontSize("var(--font-size-md)"),
		color("var(--text-dim)"),
		whiteSpace("nowrap"),
	)
	rule(".rpta-fact-val",
		fontVariantNumeric("tabular-nums"),
		fontWeight("var(--font-weight-semibold)"),
		whiteSpace("nowrap"),
	)
	rule(".rpta-fact-bar",
		position("relative"),
		height("8px"),
		borderRadius("var(--radius-pill)"),
		overflow("hidden"),
		background("color-mix(in srgb, var(--text) 8%, transparent)"),
	)
	rule(".rpta-fact-fill",
		position("absolute"),
		top("0"), left("0"), bottom("0"),
		borderRadius("var(--radius-pill)"),
	)
	rule(".rpta-fact-score",
		fontVariantNumeric("tabular-nums"),
		fontWeight("var(--font-weight-semibold)"),
		textAlign("right"),
	)
	// Wins strip: quiet celebratory chips.
	rule(".rpta-wins",
		display("flex"),
		flexWrap("wrap"),
		gap("0.4rem"),
	)
	rule(".rpta-win",
		display("inline-flex"),
		alignItems("center"),
		padding("0.3rem 0.7rem"),
		borderRadius("var(--radius-pill)"),
		border("1px solid color-mix(in srgb, var(--up) 40%, var(--border))"),
		background("color-mix(in srgb, var(--up) 8%, transparent)"),
		fontSize("var(--font-size-sm)"),
		color("var(--text)"),
	)

	// ── Money flow: in-house smooth-ribbon sankey + per-$100 companion ───────
	rule(".rpta-sankey",
		width("100%"),
		overflowX("auto"),
	)
	rule(".rpta-flow-host",
		display("block"),
		width("100%"),
	)
	rule(".rpta-flow-svg",
		display("block"),
		width("100%"),
		height("auto"),
	)
	// Labels sit directly on the ribbons; a background-colored stroke halo
	// (paint-order) keeps them readable over any ribbon color in both themes.
	rule(".rpta-flow-svg text",
		fontSize("var(--font-size-sm)"),
		prop("paint-order", "stroke"),
		prop("stroke", "var(--bg)"),
		prop("stroke-width", "4px"),
		prop("stroke-linejoin", "round"),
	)
	rule(".rpta-flow-name",
		fontWeight("var(--font-weight-semibold)"),
		fill("var(--text)"),
	)
	rule(".rpta-flow-amt",
		fill("var(--text-dim)"),
	)
	rule(".rpta-flow-link",
		prop("fill-opacity", "0.42"),
		transition("fill-opacity 0.15s ease"),
	)
	rule(".rpta-flow-link:hover",
		prop("fill-opacity", "0.74"),
	)
	rule(".rpta-flow-node",
		prop("fill-opacity", "0.92"),
	)
	rule(".rpta-flow-key",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("1rem"),
		marginTop("0.5rem"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".rpta-flow-key-item",
		display("inline-flex"),
		alignItems("center"),
		gap("0.35rem"),
	)
	rule(".rpta-flow-dot",
		display("inline-block"),
		width("10px"),
		height("10px"),
		borderRadius("var(--radius-pill)"),
		flexShrink("0"),
	)
	rule(".rpta-flow-key-note",
		color("var(--text-faint)"),
		fontStyle("italic"),
	)
	rule(".rpta-chart-legend",
		display("flex"),
		alignItems("center"),
		gap("0.4rem"),
		marginTop("0.35rem"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	// Chart plot row: y-axis anchor values beside the plot, so no chart floats
	// without its value scale. The column is exactly the SVG's 120px tall (the
	// x-label row sits below the plot, outside the axis).
	rule(".rpta-chart-body",
		display("flex"),
		gap("0.5rem"),
		alignItems("flex-start"),
	)
	rule(".rpta-yaxis",
		display("flex"),
		flexDirection("column"),
		justifyContent("space-between"),
		height("120px"),
		flexShrink("0"),
		fontSize("var(--font-size-xs)"),
		textAlign("right"),
		color("var(--text-faint)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".rpta-yaxis-wd",
		height("56px"),
	)
	rule(".rpta-chart-plot",
		flex("1"),
		minWidth("0"),
	)
	// Histogram scale caption — states what full bar width means.
	rule(".rpta-hist-scale",
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
		textAlign("right"),
		fontStyle("italic"),
	)
	// Subhead direction glyphs (↗ in, ↘ out, ⚠ watch).
	rule(".rpta-sub-glyph",
		fontWeight("var(--font-weight-semibold)"),
	)
	// Adherence month header row.
	rule(".rpta-bud-mon",
		height("auto"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		textAlign("center"),
		color("var(--text-faint)"),
		background("transparent"),
	)
	// Masthead sparkline caption.
	rule(".rpta-fig-spark-cap",
		display("block"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
	)
	// Quiet source-page links ("Net worth →") beside metrics.
	rule(".rpta-src",
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
		textDecoration("none"),
		whiteSpace("nowrap"),
	)
	rule(".rpta-src:hover",
		color("var(--accent)"),
		textDecoration("underline"),
	)
	rule(".rpta-srcrow",
		display("flex"),
		justifyContent("flex-end"),
	)
	// Spending-by-tag rows (§05): the tag reads as the chip it is elsewhere in
	// the app; the delta column tones like the category table (spend up = red).
	rule(".rpta-tag-chip",
		display("inline-block"),
		padding("0.05rem 0.5rem"),
		borderRadius("var(--radius-pill)"),
		border("1px solid var(--border)"),
		background("var(--bg-card)"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".rpta-tag-delta",
		fontSize("var(--font-size-xs)"),
		minWidth("3.4rem"),
		textAlign("right"),
		flexShrink("0"),
	)
	rule(".rpta-tag-note",
		fontSize("var(--font-size-xs)"),
	)
	// Win chips lead with a check glyph.
	rule(".rpta-win-check",
		color("var(--up)"),
		fontWeight("var(--font-weight-semibold)"),
		marginRight("0.35rem"),
	)
	// Masthead net-worth sparkline sits quietly under the figure.
	rule(".rpta-fig-spark",
		marginTop("0.35rem"),
		opacity("0.8"),
	)
	// Kept-% inline meter in the monthly review table.
	rule(".rpta-td-kept",
		minWidth("6.5rem"),
	)
	rule(".rpta-kept-meter",
		height("3px"),
		marginTop("0.25rem"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--border) 60%, transparent)"),
		overflow("hidden"),
	)
	rule(".rpta-kept-fill",
		height("100%"),
		borderRadius("var(--radius-pill)"),
		background("var(--up)"),
	)
	rule(".rpta-kept-red",
		background("var(--down)"),
	)
	// Spending-by-weekday mini bars.
	rule(".rpta-weekday",
		marginTop("0.9rem"),
	)
	rule(".rpta-wd-bars",
		display("flex"),
		alignItems("flex-end"),
		gap("0.6rem"),
		maxWidth("22rem"),
	)
	rule(".rpta-wd-col",
		flex("1"),
		display("flex"),
		flexDirection("column"),
		alignItems("center"),
		gap("0.25rem"),
	)
	rule(".rpta-wd-track",
		width("100%"),
		height("56px"),
		display("flex"),
		alignItems("flex-end"),
	)
	rule(".rpta-wd-fill",
		width("100%"),
		borderRadius("3px 3px 0 0"),
		background("color-mix(in srgb, var(--accent) 45%, transparent)"),
	)
	rule(".rpta-wd-peak",
		background("var(--accent)"),
	)
	rule(".rpta-wd-day",
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
	)
	// Category dots reuse the flow-dot circle at a smaller row scale, inline
	// with the name.
	rule(".rpta-cat-dot",
		width("8px"),
		height("8px"),
		marginRight("0.45rem"),
	)
	rule(".rpta-cat-title",
		display("inline-flex"),
		alignItems("center"),
	)
	// Section-header actions: existing controls + the ask-the-assistant button.
	rule(".rpta-sec-actions",
		display("flex"),
		alignItems("center"),
		gap("0.5rem"),
		flexShrink("0"),
	)
	rule(".rpta-ask",
		display("inline-flex"),
		alignItems("center"),
		padding("0.3rem 0.7rem"),
		border("1px solid color-mix(in srgb, var(--accent) 45%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 8%, transparent)"),
		borderRadius("var(--radius-pill)"),
		color("var(--text)"),
		fontSize("var(--font-size-xs)"),
		fontFamily("inherit"),
		cursor("pointer"),
		whiteSpace("nowrap"),
		transition("background 0.12s ease"),
	)
	rule(".rpta-ask:hover",
		background("color-mix(in srgb, var(--accent) 18%, transparent)"),
	)
	// Year-spend histograms (§04 categories, §05 tags).
	rule(".rpta-hist",
		display("flex"),
		flexDirection("column"),
		gap("0.15rem"),
		marginTop("0.6rem"),
	)
	rule(".rpta-hist-row",
		display("grid"),
		prop("grid-template-columns", "minmax(9rem, 13rem) 1fr 7rem 4.5rem 5.5rem"),
		alignItems("center"),
		gap("0.75rem"),
		padding("0.22rem 0.3rem"),
		border("none"),
		background("transparent"),
		fontFamily("inherit"),
		fontSize("var(--font-size-md)"),
		color("var(--text)"),
		textAlign("left"),
		borderRadius("var(--radius-md)"),
	)
	rule(".rpta-hist-btn",
		cursor("pointer"),
	)
	rule(".rpta-hist-btn:hover",
		background("var(--hover)"),
	)
	rule(".rpta-hist-label",
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".rpta-hist-track",
		height("14px"),
		borderRadius("var(--radius-sm)"),
		background("color-mix(in srgb, var(--border) 45%, transparent)"),
		overflow("hidden"),
	)
	rule(".rpta-hist-fill",
		height("100%"),
		borderRadius("var(--radius-sm)"),
		prop("opacity", "0.85"),
	)
	rule(".rpta-hist-amt",
		textAlign("right"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".rpta-hist-delta",
		fontSize("var(--font-size-xs)"),
		textAlign("right"),
	)
	rule(".rpta-hist-meta",
		fontSize("var(--font-size-xs)"),
		textAlign("right"),
		whiteSpace("nowrap"),
	)
	rule(".rpta-hist-row .rpta-tag-chip",
		prop("justify-self", "start"),
		maxWidth("100%"),
	)
	// Goal progress rows (§06): a coverage track with a solid saved band.
	rule(".rpta-goal-rows",
		display("flex"),
		flexDirection("column"),
		gap("0.7rem"),
		marginTop("0.6rem"),
	)
	rule(".rpta-goal-top",
		display("flex"),
		alignItems("baseline"),
		gap("0.6rem"),
		flexWrap("wrap"),
	)
	rule(".rpta-goal-name",
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".rpta-goal-fig",
		marginLeft("auto"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".rpta-goal-chip",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.05em"),
		textTransform("uppercase"),
		padding("0.1rem 0.45rem"),
		borderRadius("var(--radius-pill)"),
		border("1px solid var(--border)"),
	)
	rule(".rpta-chip-up",
		color("var(--up)"),
		borderColor("color-mix(in srgb, var(--up) 50%, var(--border))"),
	)
	rule(".rpta-chip-down",
		color("var(--down)"),
		borderColor("color-mix(in srgb, var(--down) 50%, var(--border))"),
	)
	rule(".rpta-chip-warn",
		color("var(--warn)"),
		borderColor("color-mix(in srgb, var(--warn) 50%, var(--border))"),
	)
	rule(".rpta-chip-dim",
		color("var(--text-dim)"),
	)
	rule(".rpta-goal-track",
		position("relative"),
		height("8px"),
		marginTop("0.35rem"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--border) 45%, transparent)"),
		overflow("hidden"),
	)
	rule(".rpta-goal-cov",
		position("absolute"),
		inset("0 auto 0 0"),
		prop("opacity", "0.35"),
		borderRadius("var(--radius-pill)"),
	)
	rule(".rpta-goal-saved",
		position("absolute"),
		inset("0 auto 0 0"),
		borderRadius("var(--radius-pill)"),
	)
	// Budget adherence strips (§07): twelve month cells per budget.
	rule(".rpta-bud-rows",
		display("flex"),
		flexDirection("column"),
		gap("0.45rem"),
		marginTop("0.6rem"),
	)
	rule(".rpta-bud-row",
		display("grid"),
		prop("grid-template-columns", "minmax(9rem, 16rem) 1fr minmax(9rem, auto)"),
		alignItems("center"),
		gap("0.75rem"),
		fontSize("var(--font-size-md)"),
	)
	rule(".rpta-bud-cells",
		display("flex"),
		gap("3px"),
	)
	rule(".rpta-bud-cell",
		flex("1"),
		maxWidth("2.2rem"),
		height("14px"),
		borderRadius("3px"),
	)
	rule(".rpta-bud-quiet",
		background("color-mix(in srgb, var(--border) 45%, transparent)"),
	)
	rule(".rpta-bud-under",
		background("color-mix(in srgb, var(--up) 65%, transparent)"),
	)
	rule(".rpta-bud-near",
		background("color-mix(in srgb, var(--warn) 75%, transparent)"),
	)
	rule(".rpta-bud-over",
		background("var(--down)"),
	)
	rule(".rpta-bud-verdict",
		fontSize("var(--font-size-xs)"),
		textAlign("right"),
		whiteSpace("nowrap"),
	)
	// Fee/interest rows in the problem-spots section.
	rule(".rpta-cost-kind",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.07em"),
		padding("0.1rem 0.4rem"),
		borderRadius("var(--radius-sm)"),
		background("color-mix(in srgb, var(--down) 14%, transparent)"),
		color("var(--down)"),
		marginRight("0.5rem"),
		flexShrink("0"),
	)
	// Interest-drag bar under the debt table's yearly-interest figures.
	rule(".rpta-bar-red",
		height("3px"),
		marginTop("0.25rem"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--border) 60%, transparent)"),
		overflow("hidden"),
	)
	rule(".rpta-bar-red-fill",
		height("100%"),
		borderRadius("var(--radius-pill)"),
		background("var(--down)"),
	)
	rule(".rpta-flow-side",
		display("flex"),
		flexDirection("column"),
		gap("0.5rem"),
		maxWidth("34rem"),
	)

	// ── Dense document tables ────────────────────────────────────────────────
	rule(".rpta-table",
		width("100%"),
		prop("border-collapse", "collapse"),
		fontSize("var(--font-size-md)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".rpta-table th",
		textAlign("right"),
		padding("0.35rem 0.6rem"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.06em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
		borderBottom("1px solid var(--border)"),
	)
	rule(".rpta-table th:first-child",
		textAlign("left"),
		paddingLeft("0"),
	)
	rule(".rpta-table td",
		padding("0.4rem 0.6rem"),
		borderBottom("1px solid var(--border-subtle, var(--border))"),
	)
	rule(".rpta-td-name",
		textAlign("left"),
		paddingLeft("0"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".rpta-td-num",
		textAlign("right"),
		whiteSpace("nowrap"),
	)
	rule(".rpta-td-strong",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".rpta-tr-red td",
		background("color-mix(in srgb, var(--down) 6%, transparent)"),
	)
	rule(".rpta-tr-kept td",
		borderTop("1px solid var(--border)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--up)"),
	)

	// ── Year-in-motion charts ────────────────────────────────────────────────
	rule(".rpta-charts3",
		display("grid"),
		gridTemplateColumns("repeat(auto-fit, minmax(260px, 1fr))"),
		gap("1.25rem"),
		marginTop("0.5rem"),
	)
	rule(".rpta-chart",
		display("flex"),
		flexDirection("column"),
		gap("0.4rem"),
		minWidth("0"),
	)

	// ── Category review rows ─────────────────────────────────────────────────
	rule(".rpta-narrative",
		margin("0"),
		fontSize("var(--font-size-lg)"),
		lineHeight("1.5"),
		color("var(--text)"),
		maxWidth("52rem"),
	)
	rawBlock(`.rpta-cat-head,.rpta-cat-row{display:grid;grid-template-columns:minmax(160px,2.2fr) minmax(90px,auto) minmax(80px,auto) minmax(130px,1fr) minmax(84px,auto) 3.4rem;gap:0.9rem;align-items:center}`)
	rule(".rpta-cat-head",
		padding("0.3rem 0"),
		borderBottom("1px solid var(--border)"),
	)
	rule(".rpta-cat-h, .rpta-cat-h-name",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.06em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
		textAlign("right"),
	)
	rule(".rpta-cat-h-name", textAlign("left"))
	rule(".rpta-cat-h-spark", textAlign("center"))
	rule(".rpta-cat-rows",
		display("flex"),
		flexDirection("column"),
	)
	rule(".rpta-cat-row",
		padding("0.45rem 0"),
		borderBottom("1px solid var(--border-subtle, var(--border))"),
	)
	rule(".rpta-cat-row:hover",
		background("var(--hover)"),
	)
	rule(".rpta-cat-name",
		prop("appearance", "none"),
		display("flex"),
		flexDirection("column"),
		alignItems("stretch"),
		gap("0.3rem"),
		background("transparent"),
		border("0"),
		padding("0"),
		font("inherit"),
		color("var(--text)"),
		fontWeight("var(--font-weight-semibold)"),
		textAlign("left"),
		cursor("pointer"),
		minWidth("0"),
	)
	rule(".rpta-cat-name:hover span:first-child",
		textDecoration("underline"),
		prop("text-decoration-style", "dotted"),
		prop("text-underline-offset", "3px"),
	)
	rule(".rpta-cat-amt",
		fontVariantNumeric("tabular-nums"),
		fontWeight("var(--font-weight-semibold)"),
		textAlign("right"),
		whiteSpace("nowrap"),
	)
	rule(".rpta-cat-avg, .rpta-cat-share",
		fontVariantNumeric("tabular-nums"),
		textAlign("right"),
		fontSize("var(--font-size-md)"),
		whiteSpace("nowrap"),
	)
	rule(".rpta-cat-spark",
		display("flex"),
		justifyContent("center"),
		color("var(--text-dim)"),
	)
	// FP-T2b: the payee row's shape sparkline. Narrower than the category one —
	// it sits inside a row beside a name and an amount, and at full width it would
	// read as the row's subject rather than an aside about it.
	rule(".rpta-payee-spark",
		display("flex"),
		alignItems("center"),
		color("var(--text-dim)"),
		opacity("0.8"),
		flex("0 0 auto"),
	)
	rule(".rpta-payee-spark svg",
		width("64px"),
		height("18px"),
	)
	rule(".rpta-cat-delta",
		fontSize("var(--font-size-sm)"),
		fontVariantNumeric("tabular-nums"),
		textAlign("right"),
		whiteSpace("nowrap"),
	)
	rule(".rpta-zeroed summary",
		cursor("pointer"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-md)"),
		padding("0.5rem 0"),
	)

	// ── Where-it-goes two-column layout ─────────────────────────────────────
	rule(".rpta-cols2",
		display("grid"),
		gridTemplateColumns("repeat(auto-fit, minmax(320px, 1fr))"),
		gap("1.5rem"),
	)
	rule(".rpta-col",
		display("flex"),
		flexDirection("column"),
		gap("0.6rem"),
		minWidth("0"),
	)

	// ── Watch list rows ──────────────────────────────────────────────────────
	rule(".rpta-watch-row",
		display("flex"),
		alignItems("center"),
		gap("0.9rem"),
		padding("0.4rem 0"),
		borderBottom("1px solid var(--border-subtle, var(--border))"),
	)
	rule(".rpta-watch-name",
		flex("1 1 auto"),
		minWidth("0"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".rpta-watch-delta",
		fontVariantNumeric("tabular-nums"),
		fontWeight("var(--font-weight-semibold)"),
		whiteSpace("nowrap"),
	)
	rule(".rpta-watch-amt",
		fontVariantNumeric("tabular-nums"),
		whiteSpace("nowrap"),
		color("var(--text)"),
	)

	// ── Problem lines ────────────────────────────────────────────────────────
	rule(".rpta-prob-line",
		margin("0"),
		fontSize("var(--font-size-lg)"),
		color("var(--text)"),
	)

	// ── The plan ─────────────────────────────────────────────────────────────
	rule(".rpta-plan",
		display("flex"),
		flexDirection("column"),
		gap("1rem"),
	)
	rule(".rpta-plan-item",
		display("flex"),
		alignItems("flex-start"),
		gap("1rem"),
		padding("0.9rem 1rem"),
		border("1px solid color-mix(in srgb, var(--accent) 25%, var(--border))"),
		borderRadius("var(--radius-xl)"),
		background("color-mix(in srgb, var(--accent) 4%, transparent)"),
	)
	rule(".rpta-plan-n",
		fontSize("var(--font-size-xl)"),
		lineHeight("1.1"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--accent)"),
		fontVariantNumeric("tabular-nums"),
		flexShrink("0"),
	)
	rule(".rpta-plan-body",
		display("flex"),
		flexDirection("column"),
		gap("0.25rem"),
		minWidth("0"),
	)
	rule(".rpta-plan-action",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		fontSize("var(--font-size-lg)"),
	)
	rule(".rpta-plan-detail",
		fontSize("var(--font-size-md)"),
		color("var(--text-dim)"),
	)
	rule(".rpta-plan-link",
		fontSize("var(--font-size-sm)"),
		color("var(--accent)"),
		textDecoration("none"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".rpta-plan-link:hover", textDecoration("underline"))

	// #56: a masthead figure's value is a button that opens its provenance
	// popover — the button must look exactly like the former span, with a
	// quiet dotted underline on hover as the only affordance.
	rule(".rpta-fig-btn",
		prop("background", "none"),
		prop("border", "0"),
		prop("padding", "0"),
		prop("font", "inherit"),
		prop("color", "inherit"),
		prop("text-align", "left"),
		prop("cursor", "pointer"),
	)
	rule(".rpta-fig-btn:hover, .rpta-fig-btn:focus-visible",
		prop("text-decoration", "underline dotted"),
		prop("text-underline-offset", "0.35em"),
	)
	// No display here — .hidden-menu's display:none must keep winning when the
	// popover is closed (same single-class specificity, later rule would win).
	rule(".rpta-prov-pop",
		prop("min-width", "17rem"),
		prop("max-width", "23rem"),
		prop("padding", "0.65rem 0.8rem"),
		prop("gap", "0.35rem"),
		prop("font-size", "var(--font-size-sm)"),
		prop("white-space", "normal"),
		prop("font-family", "inherit"),
	)
	rule(".rpta-prov-title",
		prop("font-weight", "var(--font-weight-semibold)"),
	)
	rule(".rpta-prov-line",
		prop("color", "var(--text-dim)"),
		prop("line-height", "1.45"),
	)

	// Print: flatten stickiness so Save-as-PDF captures the whole document.
	rawBlock(`@media print{.rpta-index{position:static;backdrop-filter:none}.rpta-sec{break-inside:avoid-page}}`)
}
