// SPDX-License-Identifier: MIT

package styles

// registerDashboardReadability gives the populated dashboard a clearer reading
// order. It keeps the established color and type system, and scopes the changes
// to the summary hero and dashboard widgets.
func registerDashboardReadability() {
	// Place the headline and its period figures side by side. The previous
	// full-width stacked rows left half the hero unused and pushed action items
	// below the first screen.
	rule(".home-hero--summary",
		display("grid"),
		gridTemplateColumns("minmax(0, 1fr) minmax(0, 1fr)"),
		prop("column-gap", "var(--space-6)"),
		prop("row-gap", "var(--space-2)"),
		alignItems("start"),
	)
	rule(".home-hero--summary .home-hero-top",
		gridColumn("1"), gridRow("1"), marginBottom("0"),
	)
	rule(".home-hero--summary .home-hero-main",
		gridColumn("1"), gridRow("2"),
		flexDirection("column"), alignItems("stretch"), gap("var(--space-2)"),
		minWidth("0"), marginBottom("0"),
	)
	rule(".home-hero--summary .home-hero-spark",
		width("100%"), minWidth("0"), maxWidth("none"),
	)
	rule(".home-hero--summary .home-hero-stats-block",
		gridColumn("2"), gridRow("1 / span 2"),
		alignSelf("center"), marginTop("0"), paddingTop("0"),
		minWidth("0"),
	)
	rule(".home-hero--summary .home-hero-stats",
		display("grid"),
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		marginTop("var(--space-2)"), paddingTop("0"), borderTop("0"),
	)
	rule(".home-hero--summary .home-hero-stat",
		marginRight("0"), padding("var(--space-2) var(--space-3)"),
		borderRight("0"), minWidth("0"),
	)
	rule(".home-hero--summary .home-hero-stat:nth-child(2n)",
		borderLeft("var(--border-hairline)"),
	)
	rule(".home-hero--summary .home-hero-stat:nth-child(n+3)",
		borderTop("var(--border-hairline)"),
	)
	rule(".home-hero--summary .home-hero-stat:last-child",
		padding("var(--space-2) var(--space-3)"),
	)
	rule(".home-hero--summary .home-hero-actions, .home-hero--summary .home-hero-quote",
		gridColumn("1 / -1"),
	)
	rule(".home-hero--summary .home-hero-actions",
		marginTop("var(--space-2)"),
	)
	// When budgets exist, put the user's daily decision first. The greeting spans
	// both columns; budget pace leads on the left and net worth becomes context.
	rule(".home-hero--budgeted .home-hero-top",
		gridColumn("1 / -1"), gridRow("1"),
	)
	rule(".home-hero--budgeted .home-hero-budget",
		gridColumn("1"), gridRow("2"),
	)
	rule(".home-hero--budgeted .home-hero-main",
		gridColumn("2"), gridRow("2"),
	)

	// Keep muted text readable at normal zoom. Sentence-case labels avoid a row
	// of tiny tracked capitals competing with the actual amounts.
	rule(".home-hero--summary .home-hero-date, .home-hero--summary .home-hero-nw-label, .home-hero--summary .home-hero-stats-window, .home-hero--summary .home-hero-stat-label",
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
		textTransform("none"), letterSpacing("0"),
	)
	rule(".home-hero--summary .home-hero-stat-value",
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".home-hero--summary .dash-preset-desc, .home-hero--summary .dash-preset-sub",
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
		lineHeight("1.35"),
	)
	rule(".home-hero--summary .dash-preset-sub", display("none"))

	// Budget pace and effective monthly limits use the same figure hierarchy as
	// the rest of the hero, with a thin meter to make pressured limits scannable.
	rule(".home-hero--summary .home-hero-budget",
		display("grid"),
		gridTemplateColumns("minmax(8.5rem, 0.75fr) minmax(0, 1.4fr)"),
		gap("var(--space-4)"),
	)
	rule(".home-hero-budget-pace",
		display("flex"), flexDirection("column"), gap("var(--space-1)"),
		paddingTop("var(--space-1)"),
	)
	rule(".home-hero-budget-label",
		fontSize("var(--font-size-sm)"), fontWeight("var(--font-weight-semibold)"),
		color("var(--text-dim)"),
	)
	rule(".home-hero-budget-count",
		fontSize("var(--font-size-hero)"), lineHeight("1.05"),
		fontWeight("var(--font-weight-semibold)"), fontVariantNumeric("tabular-nums"),
		color("var(--text)"),
	)
	rule(".home-hero-budget-detail",
		fontSize("var(--font-size-sm)"), lineHeight("1.35"),
		color("var(--text-dim)"),
	)
	rule(".home-hero-budget-limits-head, .home-hero-limit-line",
		display("flex"), alignItems("baseline"),
		justifyContent("space-between"), gap("var(--space-2)"),
	)
	rule(".home-hero-budget-limits-head", marginBottom("var(--space-2)"))
	rule(".home-hero-budget-link",
		border("0"), padding("0"), background("transparent"),
		fontSize("var(--font-size-sm)"), color("var(--accent-ink, var(--accent))"),
		cursor("pointer"), whiteSpace("nowrap"),
	)
	rule(".home-hero-budget-link:hover",
		textDecoration("underline"), textUnderlineOffset("3px"),
	)
	rule(".home-hero-budget-link:focus-visible",
		outline("2px solid var(--accent)"), outlineOffset("3px"),
	)
	rule(".home-hero-budget-rows",
		display("flex"), flexDirection("column"), gap("var(--space-2)"),
	)
	rule(".home-hero-limit-row", minWidth("0"))
	rule(".home-hero-limit-name",
		minWidth("0"), overflow("hidden"), textOverflow("ellipsis"),
		whiteSpace("nowrap"), fontSize("var(--font-size-sm)"),
		color("var(--text)"),
	)
	rule(".home-hero-limit-amount",
		fontSize("var(--font-size-sm)"), fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"), whiteSpace("nowrap"),
		color("var(--text-dim)"),
	)
	rule(".home-hero-limit-track",
		height("4px"), marginTop("var(--space-1)"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--text) 12%, transparent)"),
		overflow("hidden"),
	)
	rule(".home-hero-limit-fill",
		height("100%"), borderRadius("inherit"), background("var(--accent)"),
	)
	rule(".home-hero-limit-fill.is-hot", background("var(--warn)"))

	// A little more vertical room lets the attention and recap widgets show
	// their existing content without turning their labels into 10px captions.
	rule(".bento.no-touch-chrome",
		customProp("--cell", "172px"),
	)
	rule(".bento.no-touch-chrome .attn-group-label",
		fontSize("var(--font-size-xs)"),
		letterSpacing("0.02em"),
		color("var(--text-dim)"),
	)
	rule(".bento.no-touch-chrome .attention-text",
		whiteSpace("normal"),
		prop("display", "-webkit-box"),
		prop("-webkit-box-orient", "vertical"),
		prop("-webkit-line-clamp", "2"),
	)
	rule(".bento.no-touch-chrome .cf-recap-lbl",
		fontSize("var(--font-size-xs)"),
		letterSpacing("0"),
	)
	rule(".bento.no-touch-chrome .cf-recap-sub",
		fontSize("var(--font-size-sm)"),
	)
	rule(".bento.no-touch-chrome .cf-recap",
		gap("var(--space-2)"), padding("var(--space-2) var(--space-4)"),
	)
	rule(".bento.no-touch-chrome .cf-recap-val",
		fontSize("var(--font-size-xl)"),
	)
	rule(".bento.no-touch-chrome .w[data-widget=\"monthly-recap\"] .wh h2",
		color("var(--text)"),
	)

	// Below this width the summary reads naturally in one column. The dashboard
	// grid itself already has content-width breakpoints for its widgets.
	ruleMedia("(max-width: 900px)", ".home-hero--summary",
		display("block"),
	)
	ruleMedia("(max-width: 900px)", ".home-hero--summary .home-hero-stats-block",
		marginTop("var(--space-4)"), paddingTop("var(--space-3)"),
		borderTop("var(--border-hairline)"),
	)
	ruleMedia("(max-width: 1100px)", ".home-hero--summary .home-hero-budget",
		gridTemplateColumns("1fr"), gap("var(--space-3)"),
	)
	ruleMedia("(max-width: 900px)", ".home-hero--budgeted",
		display("flex"), flexDirection("column"), alignItems("stretch"),
	)
	ruleMedia("(max-width: 900px)", ".home-hero--budgeted .home-hero-budget",
		order("1"), alignSelf("stretch"),
	)
	ruleMedia("(max-width: 900px)", ".home-hero--budgeted .home-hero-main",
		order("2"), marginTop("var(--space-3)"),
	)
	ruleMedia("(max-width: 900px)", ".home-hero--budgeted .home-hero-actions",
		order("3"),
	)
	ruleMedia("(max-width: 900px)", ".home-hero--budgeted .home-hero-quote",
		order("4"),
	)
}
