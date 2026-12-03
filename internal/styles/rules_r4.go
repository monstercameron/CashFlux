// SPDX-License-Identifier: MIT

package styles

// registerR4Surface holds the round-4 granular spacing / small-element fixes. Registered
// after registerGenerated() so these overrides win the cascade.
func registerR4Surface() {
	// Title-less surface tiles now skip their empty header (see internal/ui/widget.go),
	// removing ~20px of dead space at the top of every surface-page tile. The body picks
	// up a small top padding so its content isn't flush against the tile's top border.
	rule(".wbody.wbody-nohead",
		paddingTop("var(--space-3)"),
	)

	// Over-income warning chip on the Budgets summary — the one budget-basis state worth
	// flagging (budgeted more than you earn). A tinted red pill with an icon, so it reads
	// as an alert instead of dim inline text lost in the "income · budgeted · …" line.
	rule(".budget-overincome-chip",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		border("1px solid color-mix(in srgb, #ef4444 45%, var(--border))"),
		background("color-mix(in srgb, #ef4444 14%, transparent)"),
		color("var(--text-down)"),
		fontWeight("var(--font-weight-semibold)"),
	)

	// "What's driving this?" disclosure on a near/over budget card — the analytical link
	// to the charges behind an overspend. Kept deliberately QUIET and monochrome: the card
	// already owns one red signal (the status line), so the driver amounts stay neutral and
	// the toggle reads as a calm caption, not a competing alert.
	rule(".budget-drivers",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		marginTop("var(--space-1)"),
	)
	// The toggle sits in a stack of static captions, so it needs to read as a CONTROL,
	// not another sentence: accent text with a persistent underline (offset), turning
	// solid accent on hover. That's enough affordance without shouting.
	rule(".budget-drivers-toggle",
		appearance("none"),
		fontFamily("inherit"),
		cursor("pointer"),
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		alignSelf("flex-start"),
		padding("0"),
		border("none"),
		background("transparent"),
		color("color-mix(in srgb, var(--accent) 82%, var(--text))"),
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-medium)"),
		prop("text-decoration", "underline"),
		prop("text-decoration-color", "color-mix(in srgb, var(--accent) 40%, transparent)"),
		prop("text-underline-offset", "2px"),
		transition("color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".budget-drivers-toggle:hover",
		color("var(--accent)"),
		prop("text-decoration-color", "var(--accent)"),
	)
	rule(".budget-drivers-chev",
		transition("transform var(--motion-fast) var(--ease-standard)"),
	)
	rule(".budget-drivers-toggle[aria-expanded=\"true\"] .budget-drivers-chev",
		transform("rotate(180deg)"),
	)
	rule(".budget-drivers-list",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		marginTop("var(--space-1)"),
	)
	rule(".budget-driver-row",
		appearance("none"),
		fontFamily("inherit"),
		cursor("pointer"),
		textAlign("left"),
		display("flex"),
		alignItems("baseline"),
		gap("var(--space-2)"),
		width("100%"),
		padding("var(--space-1) var(--space-2)"),
		border("none"),
		borderRadius("var(--radius-md)"),
		background("transparent"),
		color("var(--text)"),
		transition("background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".budget-driver-row:hover",
		background("color-mix(in srgb, var(--text) 6%, transparent)"),
	)
	rule(".budget-driver-name",
		flex("1 1 auto"),
		minWidth("0"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
		fontSize("var(--font-size-md)"),
	)
	rule(".budget-driver-recurring",
		flex("none"),
		fontSize("var(--font-size-xs)"),
		textTransform("uppercase"),
		letterSpacing("0.05em"),
		color("var(--text-dim)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-pill)"),
		padding("var(--space-1) var(--space-2)"),
	)
	rule(".budget-driver-amt",
		flex("none"),
		fontVariantNumeric("tabular-nums"),
		color("var(--text)"),
		fontSize("var(--font-size-md)"),
	)
	rule(".budget-drivers-empty",
		color("var(--text-faint)"),
		fontSize("var(--font-size-sm)"),
		margin("var(--space-1) 0 0"),
	)

	// Deep-link flash: when a notification jumps to the exact account/budget it's
	// about, that card scrolls into view and pulses an accent ring so the eye lands
	// on it immediately. The pulse is transient (added, then removed after ~1.7s) and
	// self-fades to nothing, leaving the card untouched. scroll-margin-top keeps the
	// "center" scroll clear of the sticky page header.
	rule(".deeplink-flash",
		position("relative"),
		zIndex("2"),
		borderRadius("var(--radius-lg)"),
		prop("scroll-margin-top", "96px"),
		animation("deeplink-pulse 0.9s var(--ease-exit)"),
	)
	keyframes("deeplink-pulse",
		at("0%",
			boxShadow("0 0 0 0 color-mix(in srgb, var(--accent) 70%, transparent)"),
			background("color-mix(in srgb, var(--accent) 16%, transparent)"),
		),
		at("60%",
			boxShadow("0 0 0 6px color-mix(in srgb, var(--accent) 22%, transparent)"),
		),
		at("100%",
			boxShadow("0 0 0 0 color-mix(in srgb, var(--accent) 0%, transparent)"),
			background("transparent"),
		),
	)
	// Reduced motion: no expanding pulse — a calm, brief static accent ring instead,
	// so the deep-link still signals "here" without animation.
	ruleMedia("(prefers-reduced-motion:reduce)", ".deeplink-flash",
		animation("none"),
		boxShadow("0 0 0 2px var(--accent)"),
	)

	// Bill → budget-fit chip: a small clickable pill on a bill row telling you whether
	// paying it still fits the budget tracking its category. The everyday case (it
	// fits) is deliberately QUIET — a hairline neutral pill — so it informs without
	// nagging; only the overage case takes an amber tint (amber, not the row's red
	// urgency tone, so the two signals stay distinct). Clicking it flashes the budget.
	rule(".bill-fit",
		appearance("none"),
		fontFamily("inherit"),
		cursor("pointer"),
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		border("var(--border-hairline)"),
		background("transparent"),
		transition("border-color var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".bill-fit-ok",
		color("var(--text-dim)"),
	)
	rule(".bill-fit-ok:hover",
		borderColor("var(--accent)"),
		color("var(--text)"),
	)
	// Over-state is AMBER only — the amber border/fill plus the word "over" carry the
	// signal, and the text stays neutral (--text) rather than the red --text-down, so a
	// bill that's also due-soon doesn't stack two red cues (the "one red signal" rule).
	rule(".bill-fit-over",
		color("var(--text)"),
		borderColor("color-mix(in srgb, #f59e0b 55%, var(--border))"),
		background("color-mix(in srgb, #f59e0b 12%, transparent)"),
	)
	rule(".bill-fit-over:hover",
		background("color-mix(in srgb, #f59e0b 20%, transparent)"),
	)

	// "Recent wins" celebration card — the ONE place the app spends boldness. The
	// Notification Center is otherwise all warnings; this warm, accent-tinted card
	// leads with what's going right, and a newly-reached win triggers a one-shot
	// confetti burst. Everything else in the app stays calm, so this moment lands.
	rule(".wins-card",
		prop("grid-column", "1 / -1"), // span the full notifications surface width
		position("relative"),
		overflow("hidden"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
		padding("var(--space-4) var(--space-4)"),
		marginBottom("var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("1px solid color-mix(in srgb, var(--accent) 40%, var(--border))"),
		background("linear-gradient(135deg, color-mix(in srgb, var(--accent) 10%, var(--bg-card)) 0%, var(--bg-card) 60%)"),
	)
	// A fresh win rises the card in gently on mount, once.
	rule(".wins-card-fresh",
		animation("wins-rise var(--motion-narrative) var(--ease-enter)"),
	)
	keyframes("wins-rise",
		at("0%", opacity("0"), transform("translateY(10px) scale(.99)")),
		at("100%", opacity("1"), transform("translateY(0) scale(1)")),
	)

	rule(".wins-head",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
	)
	rule(".wins-head-icon",
		width("1.35rem"),
		height("1.35rem"),
		color("var(--accent)"),
		flex("none"),
	)
	rule(".wins-title",
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-lg)"),
		color("var(--text)"),
	)
	rule(".wins-sub",
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
	)
	rule(".wins-list",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".wins-row",
		display("flex"),
		alignItems("flex-start"),
		gap("var(--space-3)"),
	)
	rule(".wins-row-icon",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		width("1.75rem"),
		height("1.75rem"),
		flex("none"),
		borderRadius("var(--radius-pill)"),
		color("var(--accent)"),
		background("color-mix(in srgb, var(--accent) 14%, transparent)"),
	)
	rule(".wins-icon-svg",
		width("1rem"),
		height("1rem"),
	)
	rule(".wins-row-title",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-md)"),
		color("var(--text)"),
	)
	rule(".wins-row-msg",
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
		marginTop("var(--space-1)"),
	)
	rule(".wins-new",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		textTransform("uppercase"),
		letterSpacing("0.06em"),
		color("var(--accent)"),
		border("1px solid color-mix(in srgb, var(--accent) 50%, var(--border))"),
		borderRadius("var(--radius-pill)"),
		padding("var(--space-1) var(--space-2)"),
	)

	// (Confetti removed — v1.2.3 motion spec §1: no confetti or playful physics
	// for financial milestones. The wins-rise entrance is the whole celebration.)
	ruleMedia("(prefers-reduced-motion:reduce)", ".wins-card-fresh",
		animation("none"),
	)

	// The "?" smart-tooltip renders through IconButton, which prepends the full `.btn`
	// base — giving it a ~41px bordered square next to a ~14px caps label on the hero /
	// budgets / goals stat labels (only the `.stat-label` scope shrank it, so Accounts was
	// fine but Dashboard/Budgets/Goals showed a floating tile). Make `.btn-icon-bare`
	// genuinely bare everywhere so the help glyph is a small inline affordance.
	rule(".btn-icon-bare",
		padding("0"),
		border("0"),
		background("transparent"),
		minHeight("0"),
		height("auto"),
		width("auto"),
		lineHeight("1"),
		boxShadow("none"),
	)
	rule(".btn-icon-bare svg",
		width("0.95em"),
		height("0.95em"),
	)

	// Budget cards span the FULL content width (one per row) instead of packing 3-up —
	// each budget reads as a full line. Size to content (drop the fixed min-height that
	// left a tall half-empty box at full width).
	rule(".bento-budgets .budget-grid",
		gridTemplateColumns("1fr"),
	)
	rule(".bento-budgets .budget",
		minHeight("0"),
	)

	// The full-width budget card's quick-metric strip: a scannable row of small
	// labelled figures (Left/day · Days left · Elapsed), set off with a hairline so it
	// reads as at-a-glance stats distinct from the prose sub-lines above it.
	rule(".budget-metrics",
		display("flex"),
		flexWrap("wrap"),
		gap("var(--space-5)"),
		marginTop("var(--space-3)"),
		paddingTop("var(--space-3)"),
		borderTop("1px solid color-mix(in srgb, var(--border) 60%, transparent)"),
	)
	rule(".budget-metric",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
	)
	rule(".budget-metric-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.07em"),
		textTransform("uppercase"),
		color("var(--text-dim)"),
	)
	rule(".budget-metric-value",
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		fontVariantNumeric("tabular-nums"),
		lineHeight("1.15"),
	)
	rule(".budget-metric-sub",
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
		fontVariantNumeric("tabular-nums"),
	)
	// Budget list name filter: a compact search field with a leading magnifier, sitting
	// above the card grid. Shown only for longer lists (gated in the tile).
	rule(".budget-search",
		position("relative"),
		display("flex"),
		alignItems("center"),
		marginBottom("var(--space-3)"),
	)
	rule(".budget-search-icon",
		position("absolute"),
		left("0.6rem"),
		color("var(--text-faint)"),
		pointerEvents("none"),
	)
	rule(".budget-search-input",
		width("100%"),
		paddingLeft("var(--space-6)"),
	)
	rule(".budget-search-empty",
		padding("var(--space-3) var(--space-1)"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-md)"),
	)
	// Explicit `order` for every budgets tile. The generated per-tile rules only cover
	// summary/toolbar/list/savings/formula, so any tile added later defaults to order:0
	// and jumps to the TOP of the surface — which is exactly what happened to
	// budget-recurring: a supporting ledger of detected commitments opened the page
	// above the month summary and the budget list itself. Every tile is numbered here
	// so the surface reads in its declared order (see budgetsWidget's spec list) and
	// the next tile added cannot silently hoist itself.
	//
	// budget-future is the one tile that genuinely leads: it self-gates to nothing
	// except when the period control is paged forward, where it stands in for the
	// month summary. Its 0 is deliberate, not a default.
	rule(".bento-budgets > .w[data-widget=\"budget-future\"]", order("0"))
	rule(".bento-budgets > .w[data-widget=\"budget-recurring\"]", order("4"))
	rule(".bento-budgets > .w[data-widget=\"budget-annualgrid\"]", order("5"))
	rule(".bento-budgets > .w[data-widget=\"budget-savings\"]", order("6"))
	rule(".bento-budgets > .w[data-widget=\"budget-formula\"]", order("7"))
	// budget-savings keeps its order:6 slot at the BOTTOM of the surface. It was
	// briefly hoisted to 2 so it sat beside the To Assign figure it edits, but the
	// spend rail folded that relationship onto the allocation bar, and a five-row
	// account form is a heavy thing to put between the summary and the budgets —
	// it pushed the list itself a full viewport down (Cam, 2026-08-31). It opens
	// collapsed instead, so the surface ends with a quiet, expandable row.
	// A budget's cross-category tracked-tag caption: a label + small #tag chips.
	rule(".budget-tag-line",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-1)"),
	)
	rule(".budget-tag-line-label",
		color("var(--text-faint)"),
	)
	rule(".budget-tag-chip",
		fontSize("var(--font-size-xs)"),
		lineHeight("1"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--accent) 14%, transparent)"),
		color("var(--text-dim)"),
		whiteSpace("nowrap"),
	)
	// This-month selection metadata in the tracked-categories/tags editor.
	rule(".budgetcat-meta",
		marginLeft("auto"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
		fontVariantNumeric("tabular-nums"),
		whiteSpace("nowrap"),
	)
	// A checked/also tag can push the meta; keep the also-note after it.
	rule(".budgetcat-row .budgetcat-meta + .budgetcat-also",
		marginLeft("var(--space-2)"),
	)
	// The tracked-categories/tags editor: two labelled sections (Categories, Tags).
	rule(".budgettrack-section",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".budgettrack-head",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		textTransform("uppercase"),
		letterSpacing("0.04em"),
		color("var(--text-faint)"),
	)
	// Cap each section's checklist so BOTH the categories and tags sections (and the
	// footer) stay visible — each list scrolls internally instead of one long column that
	// pushes the tags section off-screen.
	rule(".budgettrack-section .budgetcats-list",
		maxHeight("30vh"),
		overflowY("auto"),
	)
	// "Add a new tag" row when the search matches no existing tag.
	rule(".budgettag-add",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		width("100%"),
		padding("var(--space-2) var(--space-2)"),
		borderRadius("var(--radius-lg)"),
		border("1px dashed var(--border-strong)"),
		background("transparent"),
		color("var(--accent)"),
		fontSize("var(--font-size-md)"),
		cursor("pointer"),
		textAlign("left"),
	)
	rule(".budgettag-add:hover, .budgettag-add:focus-visible",
		background("color-mix(in srgb, var(--accent) 10%, transparent)"),
	)
	// Composite budgets show a spend-composition donut UNDER the full-width status bar: a
	// quiet horizontal strip (donut + amount legend). The bar keeps 100% width.
	rule(".budget-pie",
		display("flex"),
		alignItems("center"),
		gap("var(--space-4)"),
		margin("var(--space-2) 0 var(--space-1)"),
	)
	// Below the bar, a flex row: the status/metrics/actions stack on the left, and — when the
	// budget has a note — the note in a right-hand column (filling the otherwise-empty space).
	rule(".budget-lower",
		display("flex"),
		alignItems("flex-start"),
		gap("var(--space-5)"),
	)
	rule(".budget-lower-main",
		flex("1 1 auto"),
		minWidth("0"),
	)
	// The right column holds the note (top) and the budget's linked follow-up to-dos (below),
	// each a quiet panel top-aligned with the donut.
	rule(".budget-side-col",
		flex("0 0 clamp(220px, 32%, 360px)"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
	)
	rule(".budget-side-col .budget-notes",
		width("100%"),
		maxWidth("none"),
		marginTop("0"),
		alignItems("flex-start"),
		background("color-mix(in srgb, var(--text) 3%, transparent)"),
	)
	// A note in the panel shows more of itself before its read-more clamp.
	rule(".budget-side-col .budget-notes .acct-notes-text",
		prop("-webkit-line-clamp", "7"),
	)
	// Linked follow-up to-dos panel: a small header over the check-off rows (reusing the
	// transaction follow-up item styling).
	rule(".budget-todos",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		padding("var(--space-2) var(--space-2)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--text) 3%, transparent)"),
	)
	rule(".budget-todos-head",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		textTransform("uppercase"),
		letterSpacing("0.04em"),
		color("var(--text-faint)"),
		marginBottom("var(--space-1)"),
	)
	// Left-align the ⋯ overflow: keep it inline with the other action buttons rather than
	// shoved to the far right (overrides the generated margin-left:auto).
	rule(".bento-budgets .budget-actions .add-wrap",
		marginLeft("0"),
	)
	ruleMedia("(max-width: 720px)", ".budget-lower",
		flexDirection("column"),
	)
	rule(".budget-pie-donut",
		position("relative"),
		width("96px"),
		height("96px"),
		borderRadius("var(--radius-pill)"),
		flexShrink("0"),
	)
	rule(".budget-pie-hole",
		position("absolute"),
		top("27%"),
		left("27%"),
		right("27%"),
		bottom("27%"),
		borderRadius("var(--radius-pill)"),
		background("var(--bg-card)"),
	)
	rule(".budget-pie-legend",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
	)
	rule(".budget-pie-legrow",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		fontSize("var(--font-size-xs)"),
	)
	rule(".budget-pie-dot",
		width("9px"),
		height("9px"),
		borderRadius("var(--radius-sm)"),
		flexShrink("0"),
	)
	rule(".budget-pie-leglabel",
		color("var(--text-dim)"),
		maxWidth("10rem"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".budget-pie-legval",
		marginLeft("auto"),
		paddingLeft("var(--space-3)"),
		color("var(--text-faint)"),
		fontVariantNumeric("tabular-nums"),
	)
}
