// SPDX-License-Identifier: MIT

package styles

// registerBudgetFlexSurface emits the /budgets flex-methodology view (BG2): the
// "one number for day-to-day" surface. It is authored as a single calm instrument
// rather than a form — a large serif figure of what's still spendable, a wide
// horizon meter whose pace tick marks where the calendar sits (so a fill past the
// tick reads instantly as "spending faster than the month"), and two quiet ledgers
// for fixed commitments and non-monthly set-asides. It borrows the surface's existing
// vocabulary: the Fraunces hero numeral, uppercase micro-labels, tabular figures, and
// the accent / warn / down tones. Registered after the generated sheet so equal-
// specificity refinements win.
func registerBudgetFlexSurface() {
	// The flex methodology IS the whole budgets view, not one tile in a 4-up grid.
	// Unlike the other budget tiles it renders as a bare .budgets-flex grid child
	// (no uiw.Widget shell, so no data-widget wrapper), so target it directly: span
	// every column and, with order:3, sit right AFTER the method toolbar (order:2)
	// instead of ahead of it (the default order:0 put it above the picker).
	rule(".bento-budgets > .budgets-flex",
		prop("grid-column", "1 / -1"),
		order("3"),
	)

	// --- the card ---------------------------------------------------------------
	// Mirror the sibling .w tile shell: theme surface tokens and the theme corner
	// radius (var(--radius)) rather than a hardcoded radius, so the surface follows
	// the theming engine and sits flush with the square method-toolbar tile beside it.
	rule(".budgets-flex",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
		padding("var(--space-5) var(--space-5) var(--space-5)"),
		background("var(--bg-card)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius)"),
	)

	// --- hero band --------------------------------------------------------------
	rule(".bflex-hero",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
	)
	// Eyebrow: the kicker on the left, the classify action pinned right.
	rule(".bflex-eyebrow",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
	)
	rule(".bflex-kicker",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		minWidth("0"),
	)
	rule(".bflex-kicker-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.09em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
	)
	rule(".bflex-kicker-dot",
		width("3px"),
		height("3px"),
		borderRadius("var(--radius-pill)"),
		background("var(--text-faint)"),
		opacity("0.55"),
	)
	rule(".bflex-kicker-period",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text-dim)"),
	)
	rule(".bflex-classify", flexShrink("0"))

	// --- the live reading: serif figure + word ----------------------------------
	rule(".bflex-reading",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
	)
	rule(".bflex-figure",
		display("flex"),
		alignItems("baseline"),
		gap("var(--space-2)"),
		flexWrap("wrap"),
	)
	// The signature numeral: Fraunces, sized as the one thing the eye lands on.
	rule(".bflex-num",
		prop("font-family", "var(--font-serif)"),
		fontSize("var(--font-size-hero)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("-0.02em"),
		lineHeight("1"),
		prop("font-variant-numeric", "tabular-nums"),
		color("var(--text)"),
	)
	rule(".bflex-word",
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text-dim)"),
	)
	// Over budget flips both figure and word into the danger tone.
	rule(".bflex-figure.is-over .bflex-num", color("var(--down, #d8716f)"))
	rule(".bflex-figure.is-over .bflex-word", color("var(--down, #d8716f)"))

	// --- signature horizon meter ------------------------------------------------
	rule(".bflex-meter",
		position("relative"),
		height("14px"),
		margin("var(--space-1) 0"),
	)
	rule(".bflex-meter-track",
		position("absolute"),
		inset("0"),
		borderRadius("var(--radius)"),
		overflow("hidden"),
		background("color-mix(in srgb, var(--text-faint) 18%, transparent)"),
	)
	rule(".bflex-meter-fill",
		height("100%"),
		borderRadius("var(--radius)"),
		transition("width var(--wonder-dur-slow, var(--motion-slow)) var(--wonder-var(--ease-standard))"),
	)
	rule(".bflex-meter-fill.is-empty", background("transparent"))
	rule(".bflex-meter-fill.is-ok",
		background("linear-gradient(90deg, color-mix(in srgb, var(--accent) 78%, transparent), var(--accent))"),
	)
	rule(".bflex-meter-fill.is-warn",
		background("linear-gradient(90deg, color-mix(in srgb, var(--warn, #cfa14e) 78%, transparent), var(--warn, #cfa14e))"),
	)
	rule(".bflex-meter-fill.is-over",
		background("linear-gradient(90deg, color-mix(in srgb, var(--down, #d8716f) 78%, transparent), var(--down, #d8716f))"),
	)
	// The pace tick: where the calendar sits in the period. It protrudes past the
	// rail with a card-colored ring so it reads as a threshold, not a slice.
	rule(".bflex-meter-pace",
		position("absolute"),
		top("-3px"),
		bottom("-3px"),
		width("2px"),
		marginLeft("calc(var(--space-1) * -1)"),
		borderRadius("var(--radius-sm)"),
		background("var(--text)"),
		prop("box-shadow", "0 0 0 2px var(--bg-card)"),
	)

	// --- context line: spent-of-target · pace verdict · days left · edit ---------
	rule(".bflex-context",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap("var(--space-2) var(--space-4)"),
	)
	rule(".bflex-spent",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text-dim)"),
		prop("font-variant-numeric", "tabular-nums"),
	)
	rule(".bflex-context-right",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
	)
	// The pace verdict pill: the one-word read, tinted by state.
	rule(".bflex-pace",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-1) var(--space-2) var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-sm)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".bflex-pace-dot",
		width("0.5rem"),
		height("0.5rem"),
		borderRadius("var(--radius-pill)"),
		flexShrink("0"),
	)
	rule(".bflex-pace.is-ok",
		color("var(--accent)"),
		background("color-mix(in srgb, var(--accent) 12%, transparent)"),
	)
	rule(".bflex-pace.is-ok .bflex-pace-dot", background("var(--accent)"))
	rule(".bflex-pace.is-warn",
		color("color-mix(in srgb, var(--warn, #cfa14e) 72%, var(--text))"),
		background("color-mix(in srgb, var(--warn, #cfa14e) 15%, transparent)"),
	)
	rule(".bflex-pace.is-warn .bflex-pace-dot", background("var(--warn, #cfa14e)"))
	rule(".bflex-pace.is-over",
		color("var(--down, #d8716f)"),
		background("color-mix(in srgb, var(--down, #d8716f) 13%, transparent)"),
	)
	rule(".bflex-pace.is-over .bflex-pace-dot", background("var(--down, #d8716f)"))
	rule(".bflex-days",
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
		prop("font-variant-numeric", "tabular-nums"),
	)
	rule(".bflex-edit", flexShrink("0"))

	// --- empty state: an invitation, not a dead "$0 of $0" ----------------------
	rule(".bflex-empty",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-5)"),
		flexWrap("wrap"),
		padding("var(--space-2) 0 var(--space-2)"),
	)
	rule(".bflex-empty-copy",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		maxWidth("34rem"),
	)
	rule(".bflex-empty-title",
		prop("font-family", "var(--font-serif)"),
		fontSize("var(--font-size-2xl)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("-0.01em"),
		lineHeight("1.15"),
		color("var(--text)"),
		margin("0"),
	)
	rule(".bflex-empty-body",
		fontSize("var(--font-size-md)"),
		lineHeight("1.5"),
		color("var(--text-dim)"),
		margin("0"),
	)
	rule(".bflex-empty-cta", flexShrink("0"))

	// --- inline editor ----------------------------------------------------------
	rule(".bflex-editor",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		padding("var(--space-1) 0"),
	)
	rule(".bflex-editor-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.06em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
	)
	rule(".bflex-editor-row",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
	)
	rule(".bflex-editor-input",
		maxWidth("14rem"),
		fontSize("var(--font-size-xl)"),
		prop("font-variant-numeric", "tabular-nums"),
	)

	// --- the two ledgers: fixed commitments + non-monthly set-asides ------------
	rule(".bflex-ledgers",
		display("grid"),
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		gap("var(--space-4)"),
	)
	rule(".bflex-ledger",
		display("flex"),
		flexDirection("column"),
		background("var(--bg-elev)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius)"),
		padding("var(--space-4) var(--space-4) var(--space-4)"),
	)
	rule(".bflex-ledger-head",
		display("flex"),
		alignItems("baseline"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		paddingBottom("var(--space-2)"),
		marginBottom("var(--space-1)"),
		borderBottom("var(--border-hairline)"),
	)
	rule(".bflex-ledger-title",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.07em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
		margin("0"),
	)
	rule(".bflex-count",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text-dim)"),
		prop("font-variant-numeric", "tabular-nums"),
	)
	rule(".bflex-count.is-done", color("var(--accent)"))
	rule(".bflex-list",
		display("flex"),
		flexDirection("column"),
	)
	rule(".bflex-ledger-empty",
		fontSize("var(--font-size-sm)"),
		lineHeight("1.45"),
		color("var(--text-dim)"),
		margin("var(--space-2) 0 var(--space-1)"),
	)

	// One ledger row.
	rule(".bflex-row",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		padding("var(--space-2) 0"),
		borderTop("var(--border-subtle-line)"),
	)
	rule(".bflex-list .bflex-row:first-child", borderTop("0"))
	rule(".bflex-row-main",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		minWidth("0"),
	)
	rule(".bflex-tick", color("var(--text-faint)"))
	rule(".bflex-row.is-paid .bflex-tick", color("var(--up, #54b884)"))
	rule(".bflex-row-name",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text)"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".bflex-row-side",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		flexShrink("0"),
	)
	rule(".bflex-row-side.is-stacked",
		flexDirection("column"),
		alignItems("flex-end"),
		gap("var(--space-1)"),
	)
	rule(".bflex-row-fig",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		prop("font-variant-numeric", "tabular-nums"),
	)
	rule(".bflex-row-sub",
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
		prop("font-variant-numeric", "tabular-nums"),
	)
	// Paid/unpaid badge.
	rule(".bflex-badge",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.04em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-sm)"),
		background("color-mix(in srgb, var(--text-faint) 12%, transparent)"),
		whiteSpace("nowrap"),
	)
	rule(".bflex-badge.is-paid",
		color("var(--up, #54b884)"),
		background("color-mix(in srgb, var(--up, #54b884) 15%, transparent)"),
	)

	// --- responsive + reduced-motion --------------------------------------------
	// Stack the two ledgers on narrow viewports.
	ruleMedia("(max-width:720px)", ".bflex-ledgers", gridTemplateColumns("1fr"))
	// The empty-state CTA drops below its copy when there's no room beside it.
	ruleMedia("(max-width:640px)", ".bflex-empty",
		flexDirection("column"),
		alignItems("flex-start"),
	)
	// Honor reduced-motion: no meter fill animation.
	ruleMedia("(prefers-reduced-motion:reduce)", ".bflex-meter-fill", transition("none"))
}
