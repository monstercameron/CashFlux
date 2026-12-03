// SPDX-License-Identifier: MIT

package styles

// registerPageHeadline styles the shared page summary that opens Budgets, Transactions
// and Accounts: a large figure with its sentence beside it, an optional gauge, a quiet
// row of supporting figures, and an optional attention line.
func registerPageHeadline() {
	rule(".page-headline",
		display("flex"), flexDirection("column"), gap("var(--space-3)"), minWidth("0"),
	)
	rule(".page-headline-copy",
		display("flex"), alignItems("baseline"), flexWrap("wrap"), gap("var(--space-2) var(--space-3)"), minWidth("0"),
	)
	rule(".page-headline-figure",
		fontSize("var(--font-size-2xl)"), fontWeight("var(--font-weight-semibold)"), fontVariantNumeric("tabular-nums"), lineHeight("1.2"), color("var(--text)"),
	)
	rule(".page-headline-secondary",
		display("inline-flex"), flexWrap("wrap"), alignItems("baseline"), gap("var(--space-1) var(--space-2)"),
		fontSize("var(--font-size-md)"), fontWeight("var(--font-weight-regular)"), lineHeight("1.55"), color("var(--text)"),
	)
	rule(".page-headline-secondary .stat-sub",
		display("inline-flex"), flexDirection("row"), alignItems("center"), gap("var(--space-1)"),
	)
	rule(".page-headline + .t-caption",
		marginTop("var(--space-3)"),
	)
	rule(".page-headline-aside",
		fontSize("var(--font-size-xs)"), fontWeight("var(--font-weight-regular)"), lineHeight("1.35"), color("var(--text-dim)"), marginLeft("var(--space-2)"),
	)
	rule(".page-headline .cf-bar",
		position("relative"),
	)
	rule(".page-headline .cf-bar-pace",
		position("absolute"), top("0"), bottom("0"), width("2px"), zIndex("1"),
		background("var(--text)"), opacity("0.65"), pointerEvents("none"),
	)
	rule(".page-headline-facts",
		display("flex"), alignItems("baseline"), flexWrap("wrap"), gap("var(--space-1) var(--space-5)"),
		fontSize("var(--font-size-md)"), color("var(--text)"),
		lineHeight("1.55"),
	)
	rule(".page-headline-fact",
		display("inline-flex"), alignItems("baseline"), gap("var(--space-2)"), color("inherit"),
	)
	rule(".page-headline-fact-link",
		textDecoration("none"),
	)
	rule(".page-headline-fact-label",
		color("var(--text-dim)"),
	)
	rule(".page-headline-fact-value",
		fontWeight("var(--font-weight-semibold)"), fontVariantNumeric("tabular-nums"),
	)
	rule(".page-headline-attention",
		display("flex"), alignItems("center"), flexWrap("wrap"), gap("var(--space-2)"),
		fontSize("var(--font-size-xs)"), color("var(--text-dim)"),
	)
	rule(".page-headline-attention:empty",
		display("none"),
	)
	rule(".page-headline-top",
		display("flex"), flexWrap("wrap"), alignItems("stretch"), justifyContent("space-between"), gap("var(--space-2) var(--space-5)"), minWidth("0"),
	)
	rule(".page-headline-top > .page-headline-copy",
		flex("1 1 220px"), minWidth("0"),
	)
	rule(".page-headline-visual",
		display("flex"), alignItems("center"), flex("0 1 56%"), minWidth("180px"), maxWidth("560px"), alignSelf("start"),
		prop("mask-image", "linear-gradient(to right, transparent 0, #000 16%, #000 84%, transparent 100%)"),
		prop("-webkit-mask-image", "linear-gradient(to right, transparent 0, #000 16%, #000 84%, transparent 100%)"),
	)
	rule(".page-headline-stack",
		display("flex"), flexDirection("column"), gap("var(--space-3)"), flex("1 1 220px"), minWidth("0"),
	)
	rule(".page-headline-footer",
		fontSize("var(--font-size-xs)"), color("var(--text-dim)"),
	)
	// The footer line brings its own caption margin; the headline spaces its rows itself.
	rule("main .page-headline-footer > p.t-caption",
		marginTop("0"), marginBottom("0"),
		lineHeight("1.55"),
	)
	rule(".page-headline-footer:empty",
		display("none"),
	)
	rule(".page-headline-visual:empty",
		display("none"),
	)
	ruleMedia("(max-width: 720px)", ".page-headline-visual",
		flex("1 1 100%"), minWidth("0"), maxWidth("none"),
	)
	rule(".txn-top-actions",
		display("flex"), alignItems("center"), justifyContent("flex-end"), flexWrap("wrap"), gap("var(--space-2)"),
	)
	rule(".txn-bubble",
		display("flex"), flexDirection("column"), gap("var(--space-3)"), minWidth("0"),
		background("var(--bg-card)"), border("var(--border-hairline)"), borderRadius("var(--radius-lg)"), padding("var(--space-3)"),
	)
	rule(".txn-summary-frame",
		position("relative"),
	)
	rule(".txn-summary-frame > .txn-top-actions",
		position("absolute"), top("0"), right("0"),
	)
	// The top-right actions float over the copy column only. The padding sits on that
	// column, not on the headline, so the category bar in the footer still spans the card.
	rule(".txn-summary-frame > .page-headline > .page-headline-top > .page-headline-stack",
		paddingRight("var(--space-8)"),
	)
	ruleMedia("(max-width: 720px)", ".txn-summary-frame > .txn-top-actions",
		position("static"),
	)
	ruleMedia("(max-width: 720px)", ".txn-summary-frame > .page-headline > .page-headline-top > .page-headline-stack",
		paddingRight("0"),
	)
	// The trend draws in from the left, rising a few pixels as it fades up, so a chart
	// that arrives after its series is worked out reads as loaded rather than spawned.
	keyframes("pageHeadlineDraw",
		at("from", prop("clip-path", "inset(0 100% 0 0)"), opacity("0"), transform("translateY(6px)")),
		at("to", prop("clip-path", "inset(0 0 0 0)"), opacity("1"), transform("translateY(0)")),
	)
	keyframes("pageHeadlineFade",
		at("from", opacity("0")),
		at("to", opacity("1")),
	)
	keyframes("pageHeadlineSpin",
		at("from", transform("rotate(0deg)")),
		at("to", transform("rotate(360deg)")),
	)
	// AreaChart writes a fixed height attribute; CSS overrides it so the trend fits the text column.
	rule(".page-headline-trend-enter svg",
		height("4rem"),
	)
	rule(".page-headline-trend-enter",
		prop("animation", "pageHeadlineDraw 1100ms cubic-bezier(0.2, 0.7, 0.2, 1) both"),
	)
	rule(".page-headline-spinner",
		display("block"), width("18px"), height("18px"), marginTop("var(--space-2)"),
		borderRadius("var(--radius-pill)"), border("2px solid var(--border)"), borderTopColor("var(--accent)"),
		prop("animation", "pageHeadlineFade 400ms ease-out both, pageHeadlineSpin 900ms linear infinite"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".page-headline-trend-enter",
		prop("animation", "none"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".page-headline-spinner",
		prop("animation", "pageHeadlineSpin 2400ms linear infinite"),
	)
	rule(".acct-summary-frame",
		position("relative"),
	)
	rule(".acct-summary-frame > .acct-add-menu",
		position("absolute"), top("0"), right("0"), zIndex("2"),
	)
	ruleMedia("(max-width: 720px)", ".acct-summary-frame > .acct-add-menu",
		position("static"),
	)
}
