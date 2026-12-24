// SPDX-License-Identifier: MIT

package styles

// registerGoalsPolish delivers the glanceable Goals redesign:
//   - Carded Status Hero (.goals-hero) with an instant plain-English verdict,
//     a 3-segment proportional Health Pulse bar, and 4 balanced KPI cards;
//   - Carded toolbar (.goals-toolbar-card) housing the Goals|Earmarks tablist,
//     quick status filter pills (All / Needs plan / On track), Sort, and actions;
//   - Compact operations strip (.goals-ops-strip) for payday funding controls;
//   - Calm 2-column responsive goal-card grid (.bento-goals .goal-list) where
//     expanded cards span full width (grid-column: 1 / -1);
//   - Separated goal progress block (.goal-progress-block) with clean figures
//     above a dedicated 10px two-tone progress track (zero text-on-fill clash).
//
// 100% canonical theme tokens — zero hardcoded hex colors.
func registerGoalsPolish() {
	const (
		serif = fontSerif
		hair  = "1px solid color-mix(in srgb, var(--border) 68%, transparent)"
		track = "color-mix(in srgb, var(--text) 10%, transparent)"
		// Shared two-gap spacing standard (defined on :root in registerUIComponents):
		//   gapPanel (var(--gap-panel) = 16px) — page canvas inset & between top-level panels/cards
		//   gapItem  (var(--gap-item)  = 10px) — between sibling items/cards inside a panel or modal
		gapPanel = "var(--gap-panel)"
		gapItem  = "var(--gap-item)"
	)

	// Goals uses the shared --gap-panel between top-level bento widgets and
	// resets legacy .card margin-bottom so every panel gap comes strictly from gap.
	rule(".bento-goals",
		gap(gapPanel),
	)
	rule(".bento-goals .card",
		margin("0"),
	)

	// Remove redundant outer widget (.w / .wbody) card chrome around the Goals
	// widgets so .goals-hero, .goals-toolbar-card, and .goals-sec-card sit
	// directly on the canvas with zero double-boxing.
	rule(".bento-goals > .w",
		padding("0"),
		border("none"),
		background("transparent"),
		boxShadow("none"),
	)
	rule(".bento-goals > .w > .wbody",
		padding("0"),
	)

	// --- Glanceable Status Hero (.goals-hero) -----------------------------------
	rule(".goals-hero",
		display("flex"),
		flexDirection("column"),
		gap(gapPanel),
		padding("var(--space-4) var(--space-5) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
		boxShadow("var(--rail-accent)"),
		transition("var(--card-transition)"),
	)
	rule(".goals-hero.goals-hero-positive",
		boxShadow("var(--rail-up)"),
		background("linear-gradient(135deg, color-mix(in srgb, var(--up) 7%, var(--bg-card)), var(--bg-card) 58%)"),
	)
	rule(".goals-hero.goals-hero-attention",
		boxShadow("var(--rail-warn)"),
		background("linear-gradient(135deg, color-mix(in srgb, var(--warn) 7%, var(--bg-card)), var(--bg-card) 58%)"),
	)
	rule(".goals-hero.goals-hero-danger",
		boxShadow("var(--rail-danger)"),
		background("linear-gradient(135deg, color-mix(in srgb, var(--danger) 7%, var(--bg-card)), var(--bg-card) 58%)"),
	)
	rule(".goals-hero.goals-hero-neutral",
		boxShadow("var(--rail-muted)"),
	)

	rule(".goals-hero-top",
		display("flex"),
		alignItems("flex-start"),
		justifyContent("space-between"),
		gap("var(--space-3) var(--space-5)"),
		flexWrap("wrap"),
	)
	rule(".goals-hero-heading",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
		flex("1 1 320px"),
	)
	rule(".goals-hero-eyebrow",
		margin("0"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.09em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
	)
	rule(".goals-hero-title",
		margin("0"),
		fontFamily(serif),
		fontSize("var(--font-size-2xl)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1.18"),
		letterSpacing("-0.015em"),
		color("var(--text)"),
	)
	rule(".goals-hero-sub",
		margin("var(--space-1) 0 0"),
		fontSize("var(--font-size-sm)"),
		lineHeight("1.45"),
		color("var(--text-dim)"),
		maxWidth("68ch"),
	)

	// Verdict status pill (top right of the hero).
	rule(".goals-hero-pill",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-1) var(--space-3)"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.02em"),
		whiteSpace("nowrap"),
		flexShrink("0"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
		color("var(--text-dim)"),
	)
	rule(".goals-hero-pill.is-positive",
		background("color-mix(in srgb, var(--up) 15%, transparent)"),
		borderColor("color-mix(in srgb, var(--up) 38%, transparent)"),
		color("var(--up)"),
	)
	rule(".goals-hero-pill.is-attention",
		background("color-mix(in srgb, var(--warn) 15%, transparent)"),
		borderColor("color-mix(in srgb, var(--warn) 38%, transparent)"),
		color("var(--warn)"),
	)
	rule(".goals-hero-pill.is-danger",
		background("color-mix(in srgb, var(--danger) 15%, transparent)"),
		borderColor("color-mix(in srgb, var(--danger) 38%, transparent)"),
		color("var(--danger)"),
	)

	// Proportional 3-segment health pulse bar + inline legend + monthly pace.
	rule(".goals-pulse",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".goals-pulse-bar",
		display("flex"),
		width("100%"),
		height("10px"),
		borderRadius("var(--radius-pill)"),
		overflow("hidden"),
		gap("var(--space-1)"),
		background(track),
	)
	rule(".goals-pulse-seg",
		height("100%"),
		minWidth("4px"),
		transition("width var(--motion-data) var(--var(--ease-standard)-standard)"),
	)
	rule(".goals-pulse-seg.is-ontrack",
		background("var(--up)"),
	)
	rule(".goals-pulse-seg.is-watch",
		background("var(--warn)"),
	)
	rule(".goals-pulse-seg.is-risk",
		background("var(--danger)"),
	)
	rule(".goals-pulse-legend",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2) var(--space-4)"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".goals-pulse-item",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		fontVariantNumeric("tabular-nums"),
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".goals-pulse-dot",
		display("inline-block"),
		width("8px"),
		height("8px"),
		borderRadius("var(--radius-pill)"),
		flexShrink("0"),
	)
	rule(".goals-pulse-dot.is-ontrack",
		background("var(--up)"),
	)
	rule(".goals-pulse-dot.is-watch",
		background("var(--warn)"),
	)
	rule(".goals-pulse-dot.is-risk",
		background("var(--danger)"),
	)
	rule(".goals-pulse-dot.is-unknown",
		background("transparent"),
		border("1.5px solid var(--text-dim)"),
	)
	rule(".goals-pulse-pace",
		marginLeft("auto"),
		fontVariantNumeric("tabular-nums"),
		color("var(--text-dim)"),
	)
	rule(".goals-pulse-pace strong",
		color("var(--text)"),
		fontWeight("var(--font-weight-semibold)"),
	)

	// 4 balanced KPI cards inside the hero.
	rule(".goals-hero-kpis",
		display("grid"),
		gridTemplateColumns("repeat(4, minmax(0, 1fr))"),
		gap(gapItem),
	)
	rule(".goals-hero-kpi",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("color-mix(in srgb, var(--bg-elev) 74%, var(--bg-card))"),
	)
	rule(".goals-hero-kpi-k",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.07em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
		lineHeight("1.25"),
	)
	rule(".goals-hero-kpi-v",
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
	rule(".goals-hero-kpi-v.is-up",
		color("var(--up)"),
	)
	rule(".goals-hero-kpi-v.is-warn",
		color("var(--warn)"),
	)
	rule(".goals-hero-kpi-v.is-down",
		color("var(--danger)"),
	)
	rule(".goals-hero-kpi-sub",
		fontSize("var(--font-size-xs)"),
		lineHeight("1.35"),
		color("var(--text-dim)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".goals-hero-progress-track",
		position("relative"),
		height("7px"),
		width("100%"),
		marginTop("var(--space-1)"),
		borderRadius("var(--radius-pill)"),
		overflow("hidden"),
		background(track),
	)
	rule(".goals-hero-progress-fill",
		height("100%"),
		borderRadius("var(--radius-pill)"),
		background("linear-gradient(90deg, var(--accent), var(--up))"),
		transition("width var(--motion-data) var(--var(--ease-standard)-standard)"),
	)

	// Footer notes inside the hero (scope + saved-vs-set-aside explainer).
	rule(".goals-hero-foot",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		paddingTop("var(--space-3)"),
		borderTop(hair),
	)
	rule(".goals-hero-foot p",
		margin("0"),
		fontSize("var(--font-size-xs)"),
		lineHeight("1.45"),
		color("var(--text-dim)"),
	)

	// --- Structured 2-Row Goals Command Bar (.goals-toolbar-card) ---------------
	// Row 1 (.goals-bar-head): view switcher left, actions right.
	// Row 2 (.goals-bar-sub): status filter rail left, Sort-by picker right.
	// Unified control radius (var(--radius-lg)) and heights so every control reads
	// as one cohesive system instead of mismatched pills/boxes wrapping mid-row.
	rule(".goals-toolbar-card",
		display("flex"),
		flexDirection("column"),
		gap("0"),
		padding("0"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
		overflow("hidden"),
	)
	rule(".goals-bar-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap("var(--space-2) var(--space-4)"),
		padding("var(--space-3) var(--space-4)"),
	)
	rule(".goals-bar-actions",
		display("inline-flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		marginLeft("auto"),
	)
	rule(".goals-bar-actions .btn",
		height("36px"),
		padding("0 var(--space-3)"),
		borderRadius("var(--radius-lg)"),
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	// Unified view tabs (Goals | Earmarks): clean segmented rail matching the filter
	// rail below, replacing the legacy bottom-accent underline inside a box.
	rule(".goals-toolbar-card .goals-tabs",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		height("36px"),
		padding("var(--space-1)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
	)
	rule(".goals-toolbar-card .goals-tab",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		height("28px"),
		padding("0 var(--space-4)"),
		borderRadius("var(--radius-md)"),
		border("1px solid transparent"),
		background("transparent"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		boxShadow("none"),
		transition("background var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".goals-toolbar-card .goals-tab:hover",
		color("var(--text)"),
		background("color-mix(in srgb, var(--text) 5%, transparent)"),
	)
	rule(".goals-toolbar-card .goals-tab.is-active",
		background("color-mix(in srgb, var(--accent) 16%, var(--bg-card))"),
		border("1px solid color-mix(in srgb, var(--accent) 42%, transparent)"),
		color("var(--text)"),
		boxShadow("none"),
	)

	// Row 2: filter rail left, sort control right, on a subtly recessed band.
	rule(".goals-bar-sub",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap("var(--space-2) var(--space-4)"),
		padding("var(--space-2) var(--space-4)"),
		borderTop(hair),
		background("color-mix(in srgb, var(--bg-elev) 42%, var(--bg-card))"),
	)
	rule(".goals-filter-row",
		display("inline-flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
	)
	rule(".goals-filter-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.08em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
	)
	rule(".goals-filter-group",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		height("34px"),
		padding("var(--space-1)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
	)
	rule(".goals-filter-pill",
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
	rule(".goals-filter-pill:hover",
		color("var(--text)"),
		background("color-mix(in srgb, var(--text) 6%, transparent)"),
	)
	rule(".goals-filter-pill.is-on",
		background("color-mix(in srgb, var(--accent) 16%, var(--bg-card))"),
		borderColor("color-mix(in srgb, var(--accent) 42%, transparent)"),
		color("var(--text)"),
	)
	rule(".goals-filter-pill:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)
	rule(".goals-filter-count",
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
	rule(".goals-filter-pill.is-tone-warn .goals-filter-count",
		background("color-mix(in srgb, var(--warn) 18%, transparent)"),
		color("var(--warn)"),
	)
	rule(".goals-filter-pill.is-tone-up .goals-filter-count",
		background("color-mix(in srgb, var(--up) 18%, transparent)"),
		color("var(--up)"),
	)
	rule(".goals-sort-ctrl",
		height("34px"),
		padding("0 var(--space-3)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
		marginLeft("auto"),
	)

	// --- Main Stack + Payday Funding Strip + Section Cards ----------------------
	rule(".goals-stack",
		display("flex"),
		flexDirection("column"),
		gap(gapPanel),
	)
	rule(".goals-ops-strip",
		display("flex"),
		flexDirection("row"),
		alignItems("stretch"),
		flexWrap("wrap"),
		gap(gapItem),
	)
	rule(".goals-ops-strip > :first-child",
		flex("1 1 380px"),
		minWidth("0"),
	)
	rule(".goals-ops-strip:empty",
		display("none"),
	)
	// Unified Payday Funding Banner + Funding Order twin control: exact same
	// height (48px), matching radius-xl corners, and zero vertical offset.
	rule(".goals-ops-strip .wf-review-banner",
		minHeight("48px"),
		padding("var(--space-2) var(--space-4)"),
		gap("var(--space-3)"),
		borderRadius("var(--radius-lg)"),
		border("1px solid color-mix(in srgb, var(--accent) 28%, var(--border))"),
		background("linear-gradient(90deg, color-mix(in srgb, var(--accent) 8%, var(--bg-card)), var(--bg-card) 55%)"),
		transition("var(--card-transition)"),
	)
	rule(".goals-ops-strip .wf-review-banner:hover",
		borderColor("color-mix(in srgb, var(--accent) 52%, var(--border))"),
		background("linear-gradient(90deg, color-mix(in srgb, var(--accent) 13%, var(--bg-card)), var(--bg-elev) 65%)"),
	)
	rule(".wf-review-icon",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		width("28px"),
		height("28px"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--accent) 16%, transparent)"),
		border("1px solid color-mix(in srgb, var(--accent) 34%, transparent)"),
		color("var(--accent)"),
		flexShrink("0"),
	)
	rule(".goals-ops-strip .wf-review-title",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".goals-ops-strip .wf-review-ready",
		display("inline-flex"),
		alignItems("center"),
		padding("var(--space-1) var(--space-3)"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--up) 14%, transparent)"),
		border("1px solid color-mix(in srgb, var(--up) 32%, transparent)"),
		color("var(--up)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		marginLeft("var(--space-1)"),
	)
	rule(".goals-funding-order-wrap",
		display("flex"),
		flexDirection("column"),
		flexShrink("0"),
	)
	rule(".goals-funding-order-wrap.is-open",
		flex("1 1 100%"),
	)
	rule(".goals-ops-strip .goals-funding-order-wrap .goal-plan-toggle",
		marginTop("0"),
		height("48px"),
		padding("0 var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
		color("var(--text)"),
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		alignSelf("stretch"),
	)
	rule(".goals-ops-strip .goals-funding-order-wrap .goal-plan-toggle:hover",
		borderColor("color-mix(in srgb, var(--accent) 45%, var(--border))"),
		background("var(--bg-elev)"),
	)

	rule(".goals-sec-card",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
		margin("0"),
		padding("var(--space-4) var(--space-4) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
	)
	rule(".goals-sec-card.goals-sec-needsplan",
		borderColor("color-mix(in srgb, var(--warn) 36%, var(--border))"),
		boxShadow("var(--rail-warn)"),
	)
	rule(".goals-sec-card.goals-sec-healthy",
		boxShadow("var(--rail-up)"),
	)
	rule(".goals-sec-card.goals-sec-funds",
		boxShadow("var(--rail-accent)"),
	)
	rule(".goals-sec-card .card-head",
		marginBottom("0"),
	)
	rule(".goals-sec-hint",
		margin("0 0 var(--space-1)"),
		fontSize("var(--font-size-sm)"),
		lineHeight("1.45"),
		color("var(--text-dim)"),
	)
	rule(".goals-filter-empty",
		display("flex"),
		flexDirection("column"),
		alignItems("center"),
		justifyContent("center"),
		gap("var(--space-3)"),
		padding("var(--space-5) var(--space-4)"),
		prop("text-align", "center"),
	)

	// --- Glanceable 2-Column Goal Card Grid (expanded spans full width) ---------
	rule(".bento-goals .goal-list",
		display("grid"),
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		gap(gapItem),
		alignItems("stretch"),
	)
	rule(".bento-goals .goal-card:not(.is-compact)",
		gridColumn("1 / -1"),
	)
	rule(".bento-goals .goal-card",
		position("relative"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minHeight("auto"),
		padding("var(--space-4) var(--space-4) var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--bg-elev) 78%, var(--bg-card))"),
		boxShadow("var(--rail-up)"),
		transition("var(--card-transition)"),
	)
	rule(".bento-goals .goal-card:hover",
		borderColor("color-mix(in srgb, var(--accent) 40%, var(--border))"),
		background("var(--bg-elev)"),
		transform("none"),
	)
	rule(".bento-goals .goal-card.is-soon, .bento-goals .goal-card.is-watch",
		boxShadow("var(--rail-warn)"),
		background("color-mix(in srgb, var(--warn) 5%, var(--bg-elev))"),
	)
	rule(".bento-goals .goal-card.is-overdue, .bento-goals .goal-card.is-atrisk",
		boxShadow("var(--rail-danger)"),
		background("color-mix(in srgb, var(--danger) 6%, var(--bg-elev))"),
	)
	rule(".bento-goals .goal-card.is-done, .bento-goals .goal-card.is-final",
		boxShadow("var(--rail-up)"),
		background("color-mix(in srgb, var(--up) 5%, var(--bg-elev))"),
	)
	rule(".bento-goals .goal-card.is-paused, .bento-goals .goal-card.is-archived",
		boxShadow("var(--rail-muted)"),
	)

	rule(".bento-goals .goal-card-head",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		marginBottom("var(--space-1)"),
	)
	rule(".bento-goals .goal-card-title",
		flex("1 1 auto"),
		minWidth("0"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-lg)"),
		letterSpacing("-0.01em"),
		color("var(--text)"),
	)

	// Compact card pace reason: clean single-line explanation directly under title.
	rule(".bento-goals .goal-card.is-compact .goal-pace-reason",
		margin("var(--space-1) 0 var(--space-1)"),
		fontSize("var(--font-size-xs)"),
		lineHeight("1.35"),
		whiteSpace("nowrap"),
		overflow("hidden"),
		textOverflow("ellipsis"),
	)

	// --- Separated Progress Block (figures row ABOVE dedicated 10px track) ------
	rule(".bento-goals .goal-card-loader.goal-progress-block",
		position("static"),
		height("auto"),
		margin("var(--space-2) 0 var(--space-1)"),
		padding("0"),
		border("none"),
		borderRadius("0"),
		background("transparent"),
		overflow("visible"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".bento-goals .goal-card-loader.goal-progress-block .goal-card-loader-figs",
		position("static"),
		height("auto"),
		padding("0"),
		display("flex"),
		alignItems("baseline"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
	)
	rule(".bento-goals .goal-card-loader.goal-progress-block .budget-amount",
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
		prop("text-shadow", "none"),
	)
	rule(".bento-goals .goal-card-loader.goal-progress-block .budget-amount .budget-spent",
		color("var(--text)"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-md)"),
	)
	rule(".bento-goals .goal-card-loader.goal-progress-block .budget-pct",
		fontFamily(serif),
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		prop("text-shadow", "none"),
		lineHeight("1"),
	)
	rule("[data-theme=\"light\"] .bento-goals .goal-card-loader.goal-progress-block .budget-pct",
		color("var(--text)"),
		prop("text-shadow", "none"),
	)
	rule(".bento-goals .goal-card-loader.goal-progress-block .goal-progress-track",
		position("relative"),
		width("100%"),
		height("10px"),
		borderRadius("var(--radius-pill)"),
		overflow("hidden"),
		background(track),
	)
	rule(".bento-goals .goal-card-loader.goal-progress-block .goal-progress-track .bar-fill",
		position("absolute"),
		top("0"),
		left("0"),
		bottom("0"),
		height("100%"),
		borderRadius("var(--radius-pill)"),
		background("var(--accent)"),
		boxShadow("none"),
	)
	rule(".bento-goals .goal-card-loader.goal-progress-block .goal-progress-track .bar-fill.done, .bento-goals .goal-card-loader.goal-progress-block .goal-progress-track .bar-fill.final",
		background("var(--up)"),
	)
	rule(".bento-goals .goal-card-loader.goal-progress-block .goal-progress-track .bar-fill.soon, .bento-goals .goal-card-loader.goal-progress-block .goal-progress-track .bar-fill.near",
		background("var(--warn)"),
	)
	rule(".bento-goals .goal-card.is-atrisk .goal-pace-reason",
		color("var(--danger)"),
	)
	rule(".bento-goals .goal-card-loader.goal-progress-block .goal-progress-track .bar-fill.overdue, .bento-goals .goal-card-loader.goal-progress-block .goal-progress-track .bar-fill.over, .bento-goals .goal-card-loader.goal-progress-block .goal-progress-track .bar-fill.atrisk",
		background("var(--danger)"),
	)
	rule(".bento-goals .goal-card-loader.goal-progress-block .goal-progress-track .bar-fill.bar-earmark",
		background("repeating-linear-gradient(-45deg, color-mix(in srgb, var(--accent) 44%, transparent) 0, color-mix(in srgb, var(--accent) 44%, transparent) 4px, color-mix(in srgb, var(--accent) 16%, transparent) 4px, color-mix(in srgb, var(--accent) 16%, transparent) 8px)"),
		borderRight("1px solid color-mix(in srgb, var(--accent) 55%, transparent)"),
	)

	// --- Scannable Inset Figures Grid (.goal-figs) ------------------------------
	rule(".bento-goals .goal-figs",
		display("grid"),
		gridTemplateColumns("repeat(3, minmax(0, 1fr))"),
		gap(gapItem),
		margin("var(--space-2) 0 var(--space-2)"),
		padding("var(--space-2) 0 0"),
		borderTop(hair),
		borderBottom("none"),
	)
	rule(".bento-goals .goal-fig",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
		padding("var(--space-2) var(--space-2)"),
		borderRadius("var(--radius-md)"),
		border("1px solid color-mix(in srgb, var(--border) 60%, transparent)"),
		background("color-mix(in srgb, var(--bg-card) 75%, transparent)"),
	)
	rule(".bento-goals .goal-fig-k",
		fontSize("var(--font-size-xs)"),
		letterSpacing("0.06em"),
		prop("text-transform", "uppercase"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text-dim)"),
		whiteSpace("nowrap"),
		overflow("hidden"),
		textOverflow("ellipsis"),
	)
	rule(".bento-goals .goal-fig-v",
		fontFamily(serif),
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1.2"),
		color("var(--text)"),
		fontVariantNumeric("tabular-nums"),
		whiteSpace("nowrap"),
		overflow("hidden"),
		textOverflow("ellipsis"),
	)
	rule(".bento-goals .goal-card:not(.is-compact) .goal-fig-v",
		fontSize("var(--font-size-xl)"),
	)

	// --- Footer Action Row Alignment --------------------------------------------
	rule(".bento-goals .goal-card-actions",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		marginTop("auto"),
		paddingTop("var(--space-3)"),
		borderTop(hair),
	)
	rule(".bento-goals .goal-card-actions-right",
		display("inline-flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		marginLeft("auto"),
	)

	// Pace badge token polish (consistent crisp pills in light & dark).
	rule(".bento-goals .pace-badge",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.02em"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		whiteSpace("nowrap"),
	)
	rule(".bento-goals .pace-ontrack, .bento-goals .pace-final",
		background("color-mix(in srgb, var(--up) 15%, transparent)"),
		border("1px solid color-mix(in srgb, var(--up) 34%, transparent)"),
		color("var(--up)"),
	)
	rule(".bento-goals .pace-soon",
		background("color-mix(in srgb, var(--warn) 16%, transparent)"),
		border("1px solid color-mix(in srgb, var(--warn) 34%, transparent)"),
		color("var(--warn)"),
	)
	rule(".bento-goals .pace-overdue",
		background("color-mix(in srgb, var(--danger) 16%, transparent)"),
		border("1px solid color-mix(in srgb, var(--danger) 36%, transparent)"),
		color("var(--danger)"),
	)

	// --- Shared Goals Modal Chrome (Compare, Round-ups, Add goal) ---------------
	rule(".gmodal-form",
		display("flex"),
		flexDirection("column"),
		height("100%"),
		minHeight("0"),
	)
	rule(".gmodal-scroll",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
		padding("var(--space-4) var(--space-4) var(--space-4)"),
		flex("1 1 auto"),
		minHeight("0"),
		overflow("auto"),
	)
	// Prevent flex-column children from being vertically squished/clipped when
	// content approaches or exceeds the modal scroll viewport.
	rule(".gmodal-scroll > *",
		flexShrink("0"),
	)
	rule(".gmodal-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.08em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
	)
	rule(".gmodal-field",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		minWidth("0"),
	)
	rule(".gmodal-foot",
		display("flex"),
		alignItems("center"),
		justifyContent("flex-end"),
		gap("var(--space-2)"),
		padding("var(--space-3) var(--space-4)"),
		borderTop(hair),
		background("color-mix(in srgb, var(--bg-elev) 45%, var(--bg-card))"),
		flexShrink("0"),
	)
	rule(".gmodal-foot .btn",
		height("36px"),
		padding("0 var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
	)

	// --- Compare Goals Modal (.gcmp-*) ------------------------------------------
	rule(".gcmp-pickers",
		display("grid"),
		gridTemplateColumns("minmax(0, 1fr) auto minmax(0, 1fr)"),
		alignItems("end"),
		gap(gapItem),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("color-mix(in srgb, var(--bg-elev) 65%, var(--bg-card))"),
	)
	rule(".gcmp-picker-col",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		minWidth("0"),
	)
	rule(".gcmp-swap-btn",
		prop("appearance", "none"),
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		gap("var(--space-1)"),
		height("38px"),
		padding("0 var(--space-3)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
		color("var(--text-dim)"),
		font("inherit"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.07em"),
		cursor("pointer"),
		transition("border-color var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".gcmp-swap-btn:hover",
		borderColor("color-mix(in srgb, var(--accent) 48%, var(--border))"),
		color("var(--text)"),
		background("color-mix(in srgb, var(--accent) 10%, var(--bg-card))"),
	)
	rule(".gcmp-swap-btn:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)

	// Compact modal section header styling on shared uiw.SectionHeader.
	rule(".gmodal-sec-head",
		margin("0"),
	)
	rule(".gmodal-sec-head .cf-section-head-title",
		margin("0"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.07em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
	)
	rule(".gmodal-sec-head .cf-section-head-sub",
		margin("var(--space-1) 0 0"),
		fontSize("var(--font-size-xs)"),
	)

	// Verdict row inside shared uiw.Callout.
	rule(".gcmp-verdict-row",
		display("inline-flex"),
		alignItems("flex-start"),
		gap("var(--space-2)"),
		fontSize("var(--font-size-sm)"),
		lineHeight("1.45"),
	)
	rule(".gcmp-verdict-svg",
		color("var(--accent)"),
		marginTop("var(--space-1)"),
	)

	// Side-by-side progress glance cards above the metric table (uses shared uiw.ProgressBar).
	rule(".gcmp-cards",
		display("grid"),
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		gap(gapItem),
	)
	rule(".gcmp-card",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		minWidth("0"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("color-mix(in srgb, var(--bg-elev) 72%, var(--bg-card))"),
	)
	rule(".gcmp-card-top",
		display("flex"),
		alignItems("baseline"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
	)
	rule(".gcmp-card-name",
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		minWidth("0"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".gcmp-card-pct",
		fontFamily(serif),
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--accent)"),
		fontVariantNumeric("tabular-nums"),
		flexShrink("0"),
		lineHeight("1"),
	)
	rule(".gcmp-card-sub",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		fontVariantNumeric("tabular-nums"),
	)

	// Carded comparison table with clean right-aligned tabular numerals.
	rule(".gcmp-table-card",
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
		overflow("hidden"),
	)
	rule(".gcmp-table-card .goal-compare-table",
		width("100%"),
		prop("border-collapse", "collapse"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".gcmp-table-card .goal-compare-table thead th",
		padding("var(--space-2) var(--space-3)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.06em"),
		prop("text-transform", "uppercase"),
		color("var(--text-dim)"),
		background("color-mix(in srgb, var(--bg-elev) 75%, var(--bg-card))"),
		borderBottom(hair),
		prop("text-align", "right"),
	)
	rule(".gcmp-table-card .goal-compare-table thead th:first-child",
		prop("text-align", "left"),
		width("34%"),
	)
	rule(".gcmp-table-card .goal-compare-table tbody td",
		padding("var(--space-2) var(--space-3)"),
		borderBottom(hair),
		verticalAlign("middle"),
	)
	rule(".gcmp-table-card .goal-compare-table tbody tr:last-child td",
		borderBottom("none"),
	)
	rule(".gcmp-table-card .goal-compare-table tbody tr:hover td",
		background("color-mix(in srgb, var(--text) 3%, transparent)"),
	)
	rule(".gcmp-table-card .gcmp-metric",
		color("var(--text-dim)"),
		fontWeight("var(--font-weight-medium)"),
		prop("text-align", "left"),
	)
	rule(".gcmp-table-card .gcmp-val",
		color("var(--text)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		prop("text-align", "right"),
		whiteSpace("nowrap"),
	)

	rule(".gcmp-empty-card",
		display("flex"),
		flexDirection("column"),
		alignItems("center"),
		justifyContent("center"),
		gap("var(--space-2)"),
		padding("var(--space-6) var(--space-5)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-dashed)"),
		background("color-mix(in srgb, var(--bg-elev) 40%, transparent)"),
		prop("text-align", "center"),
	)
	rule(".gcmp-empty-icon",
		color("var(--text-dim)"),
	)
	rule(".gcmp-empty-text",
		margin("0"),
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
	)
	rule(".gcmp-form .goal-order-panel",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".gcmp-order-head",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".gcmp-order-title",
		margin("0"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.06em"),
		prop("text-transform", "uppercase"),
		color("var(--text)"),
	)
	rule(".gcmp-order-lede",
		margin("0"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".gcmp-form [data-testid=\"goal-compare-order-moot\"], .gcmp-form [data-testid=\"goal-compare-order-none\"], .gcmp-form [data-testid=\"goal-compare-order-unavailable\"]",
		margin("0"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("color-mix(in srgb, var(--bg-elev) 50%, transparent)"),
		fontSize("var(--font-size-xs)"),
		lineHeight("1.45"),
		color("var(--text-dim)"),
	)
	rule(".gcmp-elig-note",
		margin("0"),
		fontSize("var(--font-size-xs)"),
		lineHeight("1.45"),
		color("var(--text-dim)"),
	)

	// --- Round-ups Modal (.ru-*) ------------------------------------------------
	rule(".ru-enable-card",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		padding("var(--space-4) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("color-mix(in srgb, var(--bg-elev) 72%, var(--bg-card))"),
		cursor("pointer"),
		transition("border-color var(--motion-base) var(--ease-standard), background var(--motion-base) var(--ease-standard)"),
	)
	rule(".ru-enable-card.is-on",
		borderColor("color-mix(in srgb, var(--up) 45%, var(--border))"),
		background("linear-gradient(135deg, color-mix(in srgb, var(--up) 10%, var(--bg-elev)), var(--bg-card) 70%)"),
	)
	rule(".ru-enable-icon",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		width("36px"),
		height("36px"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--accent) 14%, transparent)"),
		border("1px solid color-mix(in srgb, var(--accent) 30%, transparent)"),
		color("var(--accent)"),
		flexShrink("0"),
	)
	rule(".ru-enable-card.is-on .ru-enable-icon",
		background("color-mix(in srgb, var(--up) 18%, transparent)"),
		borderColor("color-mix(in srgb, var(--up) 40%, transparent)"),
		color("var(--up)"),
	)
	rule(".ru-enable-copy",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		flex("1 1 auto"),
		minWidth("0"),
	)
	rule(".ru-enable-head",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		flexWrap("wrap"),
	)
	rule(".ru-enable-title",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".ru-enable-sub",
		margin("0"),
		fontSize("var(--font-size-xs)"),
		lineHeight("1.4"),
		color("var(--text-dim)"),
	)
	rule(".ru-enable-card .switch",
		flexShrink("0"),
	)

	rule(".ru-config-body",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
		transition("opacity var(--motion-base) var(--ease-standard)"),
	)
	rule(".ru-config-body.is-paused",
		opacity("0.72"),
	)
	rule(".ru-grid-2",
		display("grid"),
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		gap(gapItem),
	)
	rule(".ru-accounts-card",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
		padding("var(--space-4) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("color-mix(in srgb, var(--bg-elev) 55%, var(--bg-card))"),
	)
	rule(".ru-accounts-card .sweep-budgets",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		padding("var(--space-2)"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("var(--bg-card)"),
		maxHeight("195px"),
		overflow("auto"),
	)
	rule(".ru-accounts-card .sweep-budgets label",
		padding("var(--space-2) var(--space-2)"),
		borderRadius("var(--radius-md)"),
		transition("background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".ru-accounts-card .sweep-budgets label:hover",
		background("color-mix(in srgb, var(--text) 6%, transparent)"),
	)

	// --- Add Goal Modal (.gadd-*) -----------------------------------------------
	rule(".goal-add .gadd-start-card",
		display("flex"),
		flexDirection("column"),
		alignItems("stretch"),
		gap(gapItem),
		marginBottom("0"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("color-mix(in srgb, var(--bg-elev) 62%, var(--bg-card))"),
	)
	rule(".gadd-start-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
	)
	rule(".gadd-copy-wrap",
		width("210px"),
		maxWidth("100%"),
	)
	rule(".gadd-copy-wrap .field, .gadd-copy-wrap select",
		height("32px"),
		padding("0 var(--space-3)"),
		fontSize("var(--font-size-xs)"),
	)
	rule(".goal-add .goal-tmpl-chip",
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
		padding("var(--space-1) var(--space-3)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".goal-add .goal-tmpl-chip:hover",
		borderColor("color-mix(in srgb, var(--accent) 55%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 10%, var(--bg-card))"),
	)
	rule(".goal-add .goal-tmpl-chip.is-active",
		borderColor("var(--accent)"),
		background("color-mix(in srgb, var(--accent) 18%, var(--bg-card))"),
		color("var(--text)"),
		fontWeight("var(--font-weight-semibold)"),
	)

	rule(".gadd-section",
		display("flex"),
		flexDirection("column"),
		gap(gapItem),
		padding("var(--space-4) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
	)
	rule(".gadd-grid",
		display("grid"),
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		alignItems("start"),
		gap(gapItem),
	)
	rule(".gadd-grid .labeled-field, .gadd-adv-body .labeled-field",
		width("100%"),
		minWidth("0"),
	)
	rule(".gadd-grid .field, .gadd-adv-body .field",
		width("100%"),
	)
	rule(".gadd-pace-row",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".gadd-pace-row svg",
		color("var(--up)"),
	)
	rule(".gadd-kind-stack",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".gadd-kind-hint",
		fontSize("var(--font-size-xs)"),
		lineHeight("1.4"),
		color("var(--text-dim)"),
	)

	rule(".gadd-adv-card",
		display("flex"),
		flexDirection("column"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("color-mix(in srgb, var(--bg-elev) 50%, var(--bg-card))"),
		overflow("hidden"),
	)
	rule(".gadd-adv-toggle",
		prop("appearance", "none"),
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		width("100%"),
		padding("var(--space-3) var(--space-4)"),
		border("none"),
		background("transparent"),
		color("var(--text)"),
		font("inherit"),
		prop("text-align", "left"),
		cursor("pointer"),
		transition("background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".gadd-adv-toggle:hover",
		background("color-mix(in srgb, var(--text) 5%, transparent)"),
	)
	rule(".gadd-adv-copy",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
	)
	rule(".gadd-adv-title",
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".gadd-adv-hint",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".gadd-adv-body",
		display("grid"),
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		alignItems("start"),
		padding("var(--space-4) var(--space-4) var(--space-4)"),
		borderTop(hair),
		background("var(--bg-card)"),
		gap(gapItem),
	)
	rule(".gadd-sinking-card",
		display("flex"),
		alignItems("flex-start"),
		gap("var(--space-3)"),
		padding("var(--space-3) var(--space-3)"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("color-mix(in srgb, var(--bg-elev) 60%, var(--bg-card))"),
		cursor("pointer"),
	)
	rule(".gadd-sinking-copy",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".gadd-sinking-title",
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)

	// --- Edit Goal Modal (.gedit-*) ---------------------------------------------
	rule(".gedit-summary",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("color-mix(in srgb, var(--bg-elev) 70%, var(--bg-card))"),
	)
	rule(".gedit-summary-top",
		display("flex"),
		alignItems("baseline"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
	)
	rule(".gedit-summary-meta",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text-dim)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".gedit-summary-pct",
		fontFamily(serif),
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--accent)"),
		fontVariantNumeric("tabular-nums"),
		lineHeight("1"),
	)
	rule(".gedit-photo-row",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
		paddingTop("var(--space-1)"),
	)
	rule(".gedit-photo-actions",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		flex("1 1 200px"),
		minWidth("0"),
	)
	rule(".gedit-disclosure",
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("color-mix(in srgb, var(--bg-elev) 50%, var(--bg-card))"),
		overflow("hidden"),
	)
	rule(".gedit-disclosure .disclosure-btn",
		padding("var(--space-3) var(--space-4)"),
		cursor("pointer"),
		transition("background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".gedit-disclosure .disclosure-btn:hover",
		background("color-mix(in srgb, var(--text) 5%, transparent)"),
	)
	rule(".gedit-disclosure-head",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		flexWrap("wrap"),
	)
	rule(".gedit-disclosure .disclosure-body",
		padding("var(--space-3) var(--space-4) var(--space-4)"),
		borderTop(hair),
		background("var(--bg-card)"),
	)
	rule(".gedit-links-grid",
		display("grid"),
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		gap(gapItem),
	)
	rule(".gedit-links-grid .goal-link-list",
		maxHeight("180px"),
		overflow("auto"),
	)

	// --- Earmarks Clarity Surface (.ea-*) ---------------------------------------
	rule(".earmarks-mgr",
		display("flex"),
		flexDirection("column"),
		gap(gapPanel),
	)
	rule(".bento-goals .ea-map",
		gap(gapItem),
	)
	rule(".bento-goals .ea-map-figs",
		gap(gapItem),
	)
	rule(".bento-goals .ea-exp-list",
		gap(gapItem),
	)
	rule(".bento-goals .ea-goals",
		gap(gapItem),
	)
	rule(".ea-hero-card",
		boxShadow("var(--rail-accent)"),
		background("linear-gradient(135deg, color-mix(in srgb, var(--accent) 6%, var(--bg-card)), var(--bg-card) 58%)"),
	)
	rule(".ea-hero-head",
		display("flex"),
		alignItems("flex-start"),
		justifyContent("space-between"),
		gap("var(--space-3) var(--space-5)"),
		flexWrap("wrap"),
	)
	rule(".ea-hero-heading",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		flex("1 1 320px"),
		minWidth("0"),
	)
	rule(".ea-hero-explain",
		margin("var(--space-1) 0 0"),
		fontSize("var(--font-size-sm)"),
		lineHeight("1.5"),
		color("var(--text-dim)"),
		maxWidth("70ch"),
	)
	rule(".ea-how-strip",
		display("flex"),
		flexWrap("wrap"),
		gap("var(--space-2) var(--space-4)"),
		padding("var(--space-2) var(--space-3)"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("color-mix(in srgb, var(--bg-elev) 62%, transparent)"),
	)
	rule(".ea-how-step",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text)"),
	)
	rule(".ea-how-num",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		width("18px"),
		height("18px"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--accent) 18%, transparent)"),
		color("var(--accent)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		flexShrink("0"),
	)
	rule(".ea-bar-wrap",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".ea-bar-legend",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2) var(--space-4)"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".ea-dot-free",
		display("inline-block"),
		width("8px"),
		height("8px"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--text) 28%, transparent)"),
		flexShrink("0"),
	)
	rule(".ea-held-note",
		margin("0"),
		paddingTop("var(--space-2)"),
		borderTop(hair),
		fontSize("var(--font-size-xs)"),
		lineHeight("1.45"),
		color("var(--text-dim)"),
	)
	rule(".ea-claim-row",
		display("flex"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		marginTop("var(--space-1)"),
	)
	rule(".ea-claim-chip",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		border(hair),
		background("var(--bg-card)"),
		fontSize("var(--font-size-xs)"),
	)
	rule(".ea-claim-name",
		color("var(--text-dim)"),
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".ea-claim-amt",
		color("var(--text)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".ea-cover-wrap",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".ea-cover-bar",
		width("110px"),
		flexShrink("0"),
	)
	rule(".ea-goal",
		padding("var(--space-4) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("color-mix(in srgb, var(--bg-elev) 48%, var(--bg-card))"),
	)

	// --- Responsive Breakpoints -------------------------------------------------
	ruleMedia("(max-width: 980px)", ".goals-hero-kpis",
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
	)
	ruleMedia("(max-width: 860px)", ".bento-goals .goal-list",
		gridTemplateColumns("1fr"),
	)
	ruleMedia("(max-width: 560px)", ".goals-hero-kpis, .gcmp-cards, .ru-grid-2, .gedit-links-grid, .gadd-grid, .gadd-adv-body, .ea-map-figs",
		gridTemplateColumns("1fr"),
	)
	ruleMedia("(max-width: 560px)", ".gcmp-pickers",
		gridTemplateColumns("1fr"),
	)
	ruleMedia("(max-width: 560px)", ".bento-goals .goal-figs",
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
	)
	ruleMedia("(max-width: 560px)", ".goals-pulse-pace",
		marginLeft("0"),
		width("100%"),
	)
}
