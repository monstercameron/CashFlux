// SPDX-License-Identifier: MIT

package styles

// registerGoalsSurface emits the /goals redesign chrome: full-width goal cards,
// the optional (toggle-on) contribution planner, the standards-based round-ups
// modal, and the more-visual earmarks views. Registered AFTER registerGenerated()
// (see Register()), so same-selector rules here OVERRIDE the generated defaults —
// the goals redesign lives entirely in this file, never in rules_gen.go, so it
// stays conflict-free while other surfaces are edited in parallel. All colours use
// the theme tokens (var(--text)/(--border)/(--bg-card)/(--bg-elev)/--accent); never
// var(--fg)/(--line)/(--dim)/(--faint) (those are undefined and render dark).
func registerGoalsSurface() {
	// Design tokens reused below (theme-safe): a serif display face for hero numerals,
	// a faint hairline, and a subtle progress track.
	const (
		serif = fontSerif
		hair  = "1px solid color-mix(in srgb, var(--border) 60%, transparent)"
		track = "color-mix(in srgb, var(--text) 9%, transparent)"
	)

	// Section-heading counts ("Sinking funds · 2"): inline with the title, never a
	// block of their own (.budget-sub is display:block, which wrapped the count onto
	// its own line — the UX-06 formatting bug).
	rule(".goal-count-inline",
		display("inline"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-medium)"),
		whiteSpace("nowrap"),
	)

	// Payday waterfall funding lines: goal name on the left, amount right-aligned in a
	// tabular column so the figures line up regardless of name length (no ragged edge).
	rule(".wf-lines",
		width("100%"),
	)
	rule(".wf-line",
		display("flex"),
		alignItems("baseline"),
		justifyContent("space-between"),
		gap("var(--space-4)"),
		width("100%"),
	)
	rule(".wf-line-name",
		minWidth("0"),
		overflow("hidden"),
		prop("text-overflow", "ellipsis"),
		whiteSpace("nowrap"),
		color("var(--text)"),
	)
	rule(".wf-line-amt",
		flexShrink("0"),
		prop("font-variant-numeric", "tabular-nums"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)

	// --- Task 1: FULL-WIDTH goal cards -------------------------------------------
	// One card per row (was a 2-col auto-fill grid). Full width lets each card breathe
	// and lay its figures out as a scannable stat row.
	rule(".bento-goals .goal-list",
		display("grid"),
		gridTemplateColumns("1fr"),
		gap("var(--space-3)"),
		alignItems("stretch"),
	)
	// 2026-07-17 audit: tighter card box — the page listed as "very long"; the
	// density comes back through padding/loader trims, not removed content (the
	// inline everyday actions are Cam's 2026-07-16 directive and stay).
	rule(".bento-goals .goal-card",
		position("relative"),
		display("flex"),
		flexDirection("column"),
		minHeight("auto"),
		padding("var(--space-4) var(--space-4) var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--bg-elev) 55%, transparent)"),
		boxShadow("var(--rail-accent)"),
		transition("border-color var(--motion-base) var(--ease-standard), background var(--motion-base) var(--ease-standard), box-shadow var(--motion-base) var(--ease-standard)"),
	)
	rule(".bento-goals .goal-card:hover",
		borderColor("color-mix(in srgb, var(--accent) 30%, var(--border))"),
		background("color-mix(in srgb, var(--bg-elev) 80%, transparent)"),
		transform("none"),
	)
	// Header: goal name as a serif display line, badges trailing.
	rule(".bento-goals .goal-card-head",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		marginBottom("var(--space-2)"),
	)
	// Audit type system: serif is reserved for page titles, hero numbers, and
	// major report-section titles — a card title reads in the sans family.
	rule(".bento-goals .goal-card-title",
		flex("1 1 auto"),
		minWidth("0"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-xl)"),
		letterSpacing("-0.01em"),
		color("var(--text)"),
	)
	// The progress "loader": full-width, with a serif percent. 38px (audit trim).
	rule(".bento-goals .goal-card-loader",
		height("38px"),
		margin("var(--space-2) 0 0"),
		borderRadius("var(--radius-lg)"),
	)
	rule(".bento-goals .goal-card-loader .budget-amount",
		fontSize("var(--font-size-lg)"),
	)
	rule(".bento-goals .goal-card-loader .budget-pct",
		fontFamily(serif),
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
	)

	// Figures grid: the key numbers as scannable stat cells (redesign replaces the
	// run-on "$X to go · by date · save $X/mo" sentence). Auto-fit columns spread across
	// the full-width card, then wrap on narrow content columns.
	rule(".goal-figs",
		display("grid"),
		gridTemplateColumns("repeat(auto-fit, minmax(150px, 1fr))"),
		gap("var(--space-2) var(--space-5)"),
		margin("var(--space-3) 0"),
		padding("var(--space-3) 0"),
		borderTop(hair),
		borderBottom(hair),
	)
	rule(".goal-fig",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
	)
	rule(".goal-fig-k",
		fontSize("var(--font-size-xs)"),
		letterSpacing("0.09em"),
		prop("text-transform", "uppercase"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text-dim)"),
	)
	rule(".goal-fig-v",
		fontFamily(serif),
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1.15"),
		color("var(--text)"),
		fontVariantNumeric("tabular-nums"),
		whiteSpace("nowrap"),
		overflow("hidden"),
		textOverflow("ellipsis"),
	)
	// Quiet meta strip (linked account, earmark coverage, interest ETA, over-fund note).
	// Collapses entirely when a goal has nothing secondary to say.
	rule(".goal-meta",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		marginBottom("var(--space-1)"),
	)
	rule(".goal-meta:empty",
		display("none"),
	)

	// --- Task 2: OPTIONAL contribution planner (opt-in disclosure) ---------------
	// The planner is hidden by default; this chip reveals the slider inline. Aligned
	// left, quiet by default, accented when expanded.
	rule(".goal-plan-toggle",
		alignSelf("flex-start"),
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		marginTop("var(--space-2)"),
		padding("var(--space-2) var(--space-3)"),
		borderRadius("var(--radius-pill)"),
		border("var(--border-hairline)"),
		background("transparent"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-medium)"),
		cursor("pointer"),
		transition("border-color var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".goal-plan-toggle:hover",
		borderColor("color-mix(in srgb, var(--accent) 45%, var(--border))"),
		color("var(--text)"),
		background("color-mix(in srgb, var(--bg-elev) 70%, transparent)"),
	)
	rule(".goal-plan-toggle[aria-expanded=\"true\"]",
		borderColor("color-mix(in srgb, var(--accent) 55%, var(--border))"),
		color("var(--accent)"),
		background("color-mix(in srgb, var(--accent) 10%, transparent)"),
	)
	// When revealed, the planner sits just under its toggle with a little air.
	rule(".bento-goals .goal-plan",
		marginTop("var(--space-3)"),
	)
	// #65: the planner's side-by-side plan comparison — three quiet rows (25%
	// less / the current plan / 25% more), each amount → landing date; the
	// current plan carries the accent.
	rule(".goal-plan-compare",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		margin("var(--space-2) 0 var(--space-1)"),
		padding("var(--space-2) var(--space-3)"),
		border(hair),
		borderRadius("var(--radius-lg)"),
	)
	rule(".goal-plan-compare-row",
		display("flex"),
		alignItems("baseline"),
		gap("var(--space-4)"),
		fontSize("var(--font-size-md)"),
		color("var(--text-dim)"),
	)
	rule(".goal-plan-compare-name",
		flex("1 1 auto"),
		minWidth("0"),
	)
	rule(".goal-plan-compare-row.is-current",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--accent)"),
	)

	// --- Task 4: EARMARKS made visual --------------------------------------------
	// Account exposure as cards with an earmarked-vs-free coverage bar, so the split is
	// glanceable rather than a plain number table.
	rule(".ea-exp-list",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
	)
	rule(".ea-acct",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		padding("var(--space-3) var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--bg-elev) 40%, transparent)"),
	)
	rule(".ea-acct-top",
		display("flex"),
		alignItems("baseline"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap("var(--space-2) var(--space-4)"),
	)
	rule(".ea-acct-name",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		minWidth("0"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".ea-acct-figs",
		display("inline-flex"),
		alignItems("baseline"),
		gap("var(--space-4)"),
		flexWrap("wrap"),
	)
	rule(".ea-acct-earmarked",
		fontFamily(serif),
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		color("var(--accent)"),
	)
	rule(".ea-acct .ea-exp-free",
		fontVariantNumeric("tabular-nums"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-md)"),
	)
	// The coverage bar: an earmarked segment over a free track.
	rule(".ea-acct-bar",
		position("relative"),
		height("10px"),
		borderRadius("var(--radius-pill)"),
		overflow("hidden"),
		background(track),
	)
	rule(".ea-bar-fill",
		position("absolute"),
		top("0"),
		left("0"),
		height("100%"),
		borderRadius("var(--radius-pill)"),
		background("var(--accent)"),
		transition("width var(--motion-slow) var(--ease-standard)"),
	)
	rule(".ea-bar-fill.is-over",
		background("var(--danger)"),
	)
	// Add-goal quick starts: template chips + the copy-existing select on one line.
	rule(".goal-add-start",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
		marginBottom("var(--space-3)"),
		paddingBottom("var(--space-3)"),
		borderBottom("var(--border-dashed)"),
	)
	rule(".goal-add-start-chips",
		display("flex"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
	)
	rule(".goal-tmpl-chip",
		prop("appearance", "none"),
		display("inline-flex"),
		alignItems("center"),
		padding("var(--space-1) var(--space-3)"),
		border("var(--border-dashed)"),
		borderRadius("var(--radius-pill)"),
		background("transparent"),
		color("var(--text)"),
		font("inherit"),
		fontSize("var(--font-size-sm)"),
		cursor("pointer"),
		transition("border-color var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".goal-tmpl-chip:hover",
		borderColor("var(--accent)"),
		background("color-mix(in srgb, var(--accent) 8%, transparent)"),
	)
	rule(".goal-tmpl-chip:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)

	// G3: "start an earmark" chips — goals with nothing set aside yet, one click from
	// their Set-aside modal. Dashed pill treatment so they read as invitations.
	rule(".ea-start",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		marginTop("var(--space-3)"),
		paddingTop("var(--space-3)"),
		borderTop("var(--border-dashed)"),
	)
	rule(".ea-start-chips",
		display("flex"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
	)
	rule(".ea-start-chip",
		prop("appearance", "none"),
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-2) var(--space-3)"),
		border("var(--border-dashed)"),
		borderRadius("var(--radius-pill)"),
		background("transparent"),
		color("var(--text)"),
		font("inherit"),
		fontSize("var(--font-size-md)"),
		cursor("pointer"),
		transition("border-color var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".ea-start-chip:hover",
		borderColor("var(--accent)"),
		background("color-mix(in srgb, var(--accent) 8%, transparent)"),
	)
	rule(".ea-start-chip:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)
	// G4: the missed-deadline section header carries the warn tone (a decision is due).
	rule(".goals-missed-title",
		color("var(--warn, #d8a24a)"),
	)
	// The bar legend: swatches that sample the loader's two fills (solid = saved,
	// hatched = set aside) with their figures, plus the quiet "money stays put"
	// reassurance — so the striped band is self-explanatory without a tooltip.
	rule(".goal-legend",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-1) var(--space-4)"),
		margin("var(--space-2) 0 var(--space-1)"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".goal-legend-item",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		fontVariantNumeric("tabular-nums"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text)"),
	)
	// Swatches are little bar segments (wider than tall) so the earmark hatch has
	// room to read as a PATTERN at legend scale — a square this size would blur the
	// stripes into a flat lighter green.
	rule(".goal-legend-swatch",
		display("inline-block"),
		width("20px"),
		height("11px"),
		borderRadius("var(--radius-sm)"),
		flexShrink("0"),
	)
	rule(".goal-legend-swatch.is-saved",
		background("var(--accent)"),
	)
	// The bar's hatch language, re-tuned for the small size: fewer, harder stripes.
	rule(".goal-legend-swatch.is-earmark",
		background("repeating-linear-gradient(-45deg, color-mix(in srgb, var(--accent) 55%, transparent) 0, color-mix(in srgb, var(--accent) 55%, transparent) 3px, color-mix(in srgb, var(--accent) 12%, transparent) 3px, color-mix(in srgb, var(--accent) 12%, transparent) 7px)"),
		border("1px solid color-mix(in srgb, var(--accent) 45%, transparent)"),
	)
	rule(".goal-legend-note",
		color("var(--text-dim)"),
	)

	// G8: the one-click quick-fund chip under the card's bar — accent-tinted (it's the
	// primary planning gesture made instant), compact, self-explaining.
	rule(".goal-quickfund",
		margin("var(--space-1) 0 var(--space-2)"),
	)
	rule(".goal-quickfund-btn",
		prop("appearance", "none"),
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-1) var(--space-3)"),
		border("1px solid color-mix(in srgb, var(--accent) 45%, var(--border))"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--accent) 9%, transparent)"),
		color("var(--text)"),
		font("inherit"),
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-medium)"),
		cursor("pointer"),
		transition("border-color var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".goal-quickfund-btn:hover",
		borderColor("var(--accent)"),
		background("color-mix(in srgb, var(--accent) 16%, transparent)"),
	)
	rule(".goal-quickfund-btn:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)
	// The eyebrow inside the chip: a tiny tracked-caps "Suggested" in the accent, so
	// the chip reads as a proposed action rather than a done deed.
	rule(".goal-quickfund-eyebrow",
		fontSize("var(--font-size-xs)"),
		letterSpacing("0.09em"),
		prop("text-transform", "uppercase"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--accent)"),
		paddingRight("var(--space-2)"),
		marginRight("var(--space-1)"),
		borderRight("1px solid color-mix(in srgb, var(--accent) 35%, transparent)"),
	)

	// Money map: the household reconciliation strip at the top of the Earmarks tab —
	// three figures (in accounts / earmarked / free) over one stacked share bar.
	rule(".ea-map",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
	)
	rule(".ea-map-figs",
		display("grid"),
		gridTemplateColumns("repeat(3, 1fr)"),
		gap("var(--space-3)"),
	)
	// The split bar: earmarked share solid in accent, the free remainder the quiet track.
	rule(".ea-map-bar",
		position("relative"),
		height("12px"),
		borderRadius("var(--radius-pill)"),
		overflow("hidden"),
		background(track),
	)
	rule(".ea-map-bar-fill",
		position("absolute"),
		top("0"),
		left("0"),
		height("100%"),
		borderRadius("var(--radius-pill)"),
		background("var(--accent)"),
		transition("width var(--motion-slow) var(--ease-standard)"),
	)
	// Per-goal coverage bar in each goal's earmark block header, beside the % chip.
	rule(".ea-cover",
		// Same bar treatment as .ea-acct-bar (10px, same track/fill) — one coverage-bar
		// language across both earmark views, just inline-width here vs full-width there.
		position("relative"),
		width("140px"),
		height("10px"),
		borderRadius("var(--radius-pill)"),
		overflow("hidden"),
		background(track),
		flexShrink("0"),
	)
	rule(".ea-cover-fill",
		position("absolute"),
		top("0"),
		left("0"),
		height("100%"),
		borderRadius("var(--radius-pill)"),
		background("var(--accent)"),
		transition("width var(--motion-slow) var(--ease-standard)"),
	)

	// "Earmarks by goal": each goal's account rows are NESTED under its header, not flush
	// with the goal title. Indent them and hang a connector rail on the left so the
	// parent/child relationship is unambiguous (money routed to a goal — legibility matters).
	rule(".ea-goals",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
	)
	rule(".ea-goal-head",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2) var(--space-3)"),
		marginBottom("var(--space-2)"),
	)
	rule(".ea-goal-name",
		flex("1 1 auto"),
		minWidth("0"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".ea-goal-rows",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		marginLeft("var(--space-2)"),
		paddingLeft("var(--space-4)"),
		borderLeft("2px solid color-mix(in srgb, var(--border) 80%, transparent)"),
	)
	rule(".ea-row",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
	)
	rule(".ea-row-acct",
		flex("1 1 auto"),
		minWidth("0"),
		color("var(--text-dim)"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".ea-row-amt",
		fontVariantNumeric("tabular-nums"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
}
