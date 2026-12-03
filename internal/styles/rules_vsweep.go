// SPDX-License-Identifier: MIT

package styles

// registerVSweep holds the CSS for the 2026-07-03 world-class visual/UX sweep's
// remaining tickets (C340–C362). Registered last so these overrides win over the
// base rules they refine.
func registerVSweep() {
	// ── C342/C343: name the window over the hero's stat row ─────────────────
	// The four figures (income / spending / net / savings rate) cover the
	// SELECTED period, not "this month" — and the savings rate among them is the
	// one most often read against /health's three-month average. The caption
	// carries the spacing the row used to own so the two read as one block.
	rule(".home-hero-stats-block",
		marginTop("var(--space-4)"),
		paddingTop("var(--space-4)"),
	)
	rule(".home-hero-stats-block .home-hero-stats",
		marginTop("0"),
		paddingTop("var(--space-2)"),
	)
	// The always-on period chip reads quieter than the "Today" exception chip it
	// shares a slot with: one is context, the other is a warning that a figure
	// ignores the picker.
	rule(".w-today.w-window",
		borderStyle("dashed"),
		textTransform("none"),
		letterSpacing("0.02em"),
	)

	// ── C353: the real rate sits beside the abstract score ──────────────────
	rule(".alloc-dest-chip-real",
		marginLeft("var(--space-1)"),
		fontVariantNumeric("tabular-nums"),
	)

	// ── C348: /subscriptions keeps its actions until you reach for them ─────
	// A list of twenty rows carrying two resting buttons each is forty controls
	// competing with the twenty numbers the page is actually about. "Remind me"
	// is a rare action; it fades in on hover or keyboard focus, the way the
	// transactions ledger already does it. It stays visible whenever the row is
	// focused within, so it is never keyboard-unreachable, and stays visible
	// unconditionally on touch, where there is no hover to reveal it on.
	rule(".sub-row .sub-actions .btn-reveal",
		opacity("0"),
		transition("opacity var(--motion-quick, var(--motion-fast)) var(--ease-standard)"),
	)
	rule(".sub-row:hover .sub-actions .btn-reveal, .sub-row:focus-within .sub-actions .btn-reveal",
		opacity("1"),
	)
	ruleMedia("(hover: none)", ".sub-row .sub-actions .btn-reveal",
		opacity("1"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".sub-row .sub-actions .btn-reveal",
		transition("none"),
	)

	// Cross-links between the page's three views of the same subscriptions.
	rule(".subs-xlink",
		marginTop("var(--space-2)"),
		fontSize("var(--font-size-xs)"),
	)

	// ── C357: the rules list IS the ordering surface ────────────────────────
	// The precedence number moved onto the row when the duplicate "Rule order"
	// section was retired. Quiet and tabular so it reads as an index, not a
	// figure competing with the match count on the right.
	rule(".rule-prec",
		flex("none"),
		minWidth("1.25rem"),
		fontVariantNumeric("tabular-nums"),
		fontSize("var(--font-size-xs)"),
		textAlign("right"),
	)

	// ── C358: the plan's arc, quiet under its ending figure ─────────────────
	rule(".plan-scenario-arc",
		display("block"),
		fontSize("var(--font-size-xs)"),
		marginTop("var(--space-1)"),
	)

	// ── C360: the category map is navigation, so its chips look reachable ───
	rule("a.cat-map-chip, a.cat-map-sub",
		textDecoration("none"),
		color("inherit"),
		cursor("pointer"),
	)
	rule("a.cat-map-chip:hover, a.cat-map-sub:hover, a.cat-map-chip:focus-visible, a.cat-map-sub:focus-visible",
		borderColor("var(--accent)"),
		color("var(--text)"),
	)

	// ── C379: the target tick on a drift bar ────────────────────────────────
	// The bar's LENGTH is the current weight and the tick marks the target, so
	// "on target" reads as a full-looking bar with the tick at its end rather
	// than as an empty bar — the same value-on-a-scale reading the health
	// factors use.
	rule(".inv-alloc-track",
		position("relative"),
	)
	rule(".inv-drift-tick",
		position("absolute"),
		top("-2px"),
		bottom("-2px"),
		width("2px"),
		background("var(--text)"),
		opacity("0.55"),
	)
	rule(".inv-drift-over",
		color("var(--warn, var(--text))"),
	)
	rule(".inv-drift-under",
		color("var(--text-dim)"),
	)

	rule(".home-hero-stats-window",
		margin("0"),
		letterSpacing("0.04em"),
		textTransform("uppercase"),
		fontSize("var(--font-size-xs)"),
	)
	// ─── C402: to-do bulk selection ──────────────────────────────────────────
	// The bar sits above the list and stays put while you scroll a long page —
	// a selection you built over three screenfuls with the action bar scrolled
	// off the top is a selection you cannot act on.
	rule(".todo-bulk-entry",
		display("flex"),
		justifyContent("flex-end"),
		marginBottom("var(--space-2)"),
	)
	rule(".todo-bulkbar",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-2)"),
		position("sticky"),
		top("0"),
		zIndex("3"),
		padding("var(--space-2) var(--space-3)"),
		marginBottom("var(--space-3)"),
		borderRadius("var(--radius)"),
		border("var(--border-hairline)"),
		background("var(--surface-2, var(--surface))"),
	)
	rule("input[type=\"checkbox\"].todo-select",
		flex("0 0 auto"),
		width("1rem"),
		height("1rem"),
		marginRight("var(--space-1)"),
		accentColor("var(--accent)"),
		cursor("pointer"),
	)

	// ─── C405: the ready-made automation gallery ─────────────────────────────
	rule(".wf-preset-grid",
		display("grid"),
		gridTemplateColumns("repeat(auto-fill, minmax(15rem, 1fr))"),
		gap("var(--space-3)"),
	)
	rule(".wf-preset-card",
		display("flex"),
		flexDirection("column"),
		alignItems("flex-start"),
		gap("var(--space-2)"),
		padding("var(--space-4)"),
		borderRadius("var(--radius)"),
		border("var(--border-hairline)"),
		background("var(--surface)"),
	)
	rule(".wf-preset-name",
		margin("0"),
		fontSize("var(--font-size-lg)"),
		lineHeight("1.3"),
	)
	rule(".wf-preset-desc",
		margin("0"),
		flex("1 1 auto"),
		fontSize("var(--font-size-sm)"),
		lineHeight("1.45"),
		color("var(--text-dim)"),
	)
	rule(".wf-preset-meta",
		display("flex"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
	)

	// ─── C404: one adaptive to-do toolbar ────────────────────────────────────
	// The row holds the two controls every session touches (which view, which
	// lens) and hands the rest to the FilterToolbar, which grows into the slack.
	rule(".todo-cmdbar .cmdbar-single",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-3)"),
	)
	rule(".cmdbar-grow",
		flex("1 1 22rem"),
		minWidth("0"),
	)
	// Inside the popover the controls stack: they were cramped side by side in the
	// old bar, which is a large part of why they read as clutter.
	rule(".todo-filter-fields",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".todo-filter-fields .todo-ctrl",
		width("100%"),
		justifyContent("space-between"),
	)
	rule(".todo-filter-row",
		display("flex"),
		gap("var(--space-2)"),
	)

	// ─── C399: the goal contribution-history rail ────────────────────────────
	rule(".goal-hist",
		marginTop("var(--space-3)"),
		paddingTop("var(--space-3)"),
		borderTop("var(--border-hairline)"),
	)
	rule(".goal-hist-head",
		display("flex"),
		flexWrap("wrap"),
		alignItems("baseline"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
		marginBottom("var(--space-2)"),
	)
	rule(".goal-hist-bars",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".goal-hist-row",
		display("grid"),
		gridTemplateColumns("4.5rem 1fr auto"),
		alignItems("center"),
		gap("var(--space-2)"),
		fontSize("var(--font-size-xs)"),
	)
	rule(".goal-hist-month, .goal-hist-amt",
		color("var(--text-dim)"),
		whiteSpace("nowrap"),
	)
	rule(".goal-hist-amt",
		textAlign("right"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".goal-hist-track",
		position("relative"),
		height("0.6rem"),
		borderRadius("var(--radius-pill)"),
		background("var(--surface-2, var(--border))"),
		overflow("visible"),
	)
	rule(".goal-hist-fill",
		display("block"),
		height("100%"),
		borderRadius("var(--radius-pill)"),
		background("var(--accent)"),
	)
	// A month that missed its plan is toned down rather than alarmed: this is a
	// record of what happened, not a warning about what will.
	rule(".goal-hist-fill.is-short",
		background("var(--text-faint)"),
	)
	// The plan marker sits ON the track, so clearing the line is a glance instead
	// of a comparison between two bar lengths.
	rule(".goal-hist-plan",
		position("absolute"),
		top("-2px"),
		bottom("-2px"),
		width("2px"),
		background("var(--text)"),
		opacity("0.5"),
	)
	rule(".goal-hist-legend",
		margin("var(--space-2) 0 0"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
	)

	// ─── C383: the report window picker ──────────────────────────────────────
	rule(".rpta-range",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		margin("var(--space-2) 0 var(--space-3)"),
	)
	rule(".rpta-range-row",
		display("flex"),
		flexWrap("wrap"),
		alignItems("flex-end"),
		gap("var(--space-3)"),
	)
	rule(".rpta-range-ctrl",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".rpta-range-custom",
		display("flex"),
		flexWrap("wrap"),
		alignItems("flex-end"),
		gap("var(--space-3)"),
	)
	rule(".rpta-range-hint, .rpta-range-resolved",
		margin("0"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
	)
	// The resolved-window line is the answer to "what am I looking at", so it
	// reads a step stronger than the hint beside it.
	rule(".rpta-range-resolved",
		color("var(--text-dim)"),
	)

	// ─── C385: the per-section methodology drawer ────────────────────────────
	// Quiet by default and quiet when open: reference material sits under the
	// section it explains without competing with it.
	rule(".rpta-method",
		marginTop("var(--space-3)"),
		paddingTop("var(--space-3)"),
		borderTop("var(--border-dashed)"),
		fontSize("var(--font-size-xs)"),
	)
	rule(".rpta-method-sum",
		cursor("pointer"),
		color("var(--text-dim)"),
		listStyle("none"),
	)
	rule(".rpta-method-sum:hover",
		color("var(--text)"),
	)
	rule(".rpta-method-body",
		display("grid"),
		gridTemplateColumns("repeat(auto-fit, minmax(16rem, 1fr))"),
		gap("var(--space-4)"),
		marginTop("var(--space-3)"),
	)
	rule(".rpta-method-list",
		margin("var(--space-1) 0 0"),
		paddingLeft("var(--space-4)"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		color("var(--text-dim)"),
		lineHeight("1.5"),
	)
	rule(".rpta-method-bmks > li",
		display("flex"),
		flexDirection("column"),
	)
	rule(".rpta-method-bmk",
		color("var(--text)"),
	)
	// The source sits directly under the value it attributes, never as a
	// footnote — an unsourced-looking benchmark is what this drawer exists to fix.
	rule(".rpta-method-src",
		color("var(--text-faint)"),
		fontSize("var(--font-size-xs)"),
	)

	// ─── C384: printing the report ───────────────────────────────────────────
	// "Save as PDF" is the browser's print dialog, so print IS the export format
	// for the whole narrative. The base sheet already strips the app shell; what
	// it did not know about is the report's own navigation chrome and its chapter
	// structure.
	//
	// Each numbered section starts a fresh page. A twelve-chapter review whose
	// chapters straddle page breaks is a document nobody can hand to anyone, and
	// the sections are already self-contained — that is what the numbering means.
	ruleMedia("print", ".rpta-sec",
		prop("break-before", "page"),
		prop("page-break-before", "always"),
	)
	// …except the first, which would otherwise leave a blank sheet behind the
	// masthead.
	ruleMedia("print", ".rpta-sec:first-of-type",
		prop("break-before", "auto"),
		prop("page-break-before", "auto"),
	)
	// Report navigation is worthless on paper: jump links point nowhere, the
	// window picker cannot be operated, and the ask-the-assistant buttons are
	// affordances for a screen.
	ruleMedia("print", ".rpta-index, .rpta-range, .rpta-sec-actions, .rpta-drill, "+
		".rpta-scope-toggle, .rpta-toolbar, .rpta-srclink, .rpta-partial-chip",
		display("none !important"),
	)
	// A section heading must never be the last thing on a page.
	ruleMedia("print", ".rpta-sec-head",
		prop("break-after", "avoid"),
		prop("page-break-after", "avoid"),
	)
	ruleMedia("print", ".rpta-cat-row, .rpta-flow-row, .goal-hist-row",
		breakInside("avoid"),
		pageBreakInside("avoid"),
	)
	// The methodology drawer prints in whatever state the reader left it, which
	// is the point — but an open one must not split across a page break.
	ruleMedia("print", ".rpta-method",
		breakInside("avoid"),
		pageBreakInside("avoid"),
	)
	// A <details> the reader opened stays open on paper; native print behaviour
	// already does this, and forcing them all open would print eleven appendices
	// nobody asked for.
	ruleMedia("print", ".rpta-masthead",
		prop("break-after", "page"),
		prop("page-break-after", "always"),
	)

	// ─── C386: a drillable mark inside a quiet row ───────────────────────────
	// The row label becomes a button, so it must read as the label it replaced
	// until it is hovered — a list of six link-blue payee names would shout.
	rule(".rpta-row-drill",
		padding("0"),
		border("0"),
		background("none"),
		font("inherit"),
		color("inherit"),
		textAlign("left"),
		cursor("pointer"),
	)
	rule(".rpta-row-drill:hover, .rpta-row-drill:focus-visible",
		color("var(--accent)"),
		textDecoration("underline"),
	)

	// ─── C408: the evidence drawer on a notification row ─────────────────────
	rule(".notif-why",
		marginTop("var(--space-1)"),
		paddingLeft("calc(var(--space-6) + var(--space-3))"),
		fontSize("var(--font-size-xs)"),
	)
	rule(".notif-why-sum",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		cursor("pointer"),
		color("var(--text-faint)"),
		listStyle("none"),
		transition("color var(--reveal-duration) var(--reveal-var(--ease-standard))"),
	)
	rule(".notif-why-sum::-webkit-details-marker",
		display("none"),
	)
	rule(".notif-why-sum::before",
		content("\"▸\""),
		display("inline-block"),
		fontSize("var(--font-size-xs)"),
		transition("transform var(--reveal-duration) var(--reveal-var(--ease-standard))"),
	)
	rule(".notif-why[open] .notif-why-sum::before",
		transform("rotate(90deg)"),
	)
	rule(".notif-why-sum:hover",
		color("var(--text-dim)"),
	)
	rule(".notif-why-body",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		marginTop("var(--space-2)"),
		paddingLeft("var(--space-3)"),
		borderLeft("2px solid var(--border)"),
	)
	rule(".notif-why-row",
		display("grid"),
		gridTemplateColumns("6.5rem 1fr"),
		gap("var(--space-2)"),
	)
	rule(".notif-why-label",
		color("var(--text-faint)"),
	)
	rule(".notif-why-val",
		color("var(--text-dim)"),
	)
	rule(".notif-why-link",
		marginTop("var(--space-1)"),
		color("var(--accent)"),
	)

	// ─── C407: whose alert this is ───────────────────────────────────────────
	// A quiet chip, not a badge: it identifies, it does not rank. The severity
	// tag beside it is the thing that should carry colour.
	rule(".notif-member-chip",
		marginLeft("var(--space-2)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		border("var(--border-hairline)"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		whiteSpace("nowrap"),
	)
	rule(".notif-member-lens",
		maxWidth("11rem"),
	)

	// ─── Forward projection under the account balance chart ────────────────
	// A projection sits beside a record of what actually happened, so it must not look as
	// certain. It is drawn as a faint dashed rule with a muted label.
	rule(".acct-fwd",
		marginTop("var(--space-2)"),
		paddingTop("var(--space-2)"),
		borderTop("var(--border-dashed)"),
	)
	rule(".acct-fwd-head",
		display("flex"),
		flexWrap("wrap"),
		alignItems("baseline"),
		gap("var(--space-2)"),
	)
	rule(".acct-fwd-label",
		color("var(--text-dim)"),
		textTransform("uppercase"),
		letterSpacing("0.04em"),
		fontSize("var(--font-size-xs)"),
	)
	// A projected negative balance is the one reading here that uses the warning color.
	rule(".acct-fwd-warn",
		color("var(--warn, var(--text))"),
	)
	rule(".acct-fwd-note",
		display("block"),
		marginTop("var(--space-1)"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)

	// ─── C376: the holdings paste importer ───────────────────────────────────
	rule(".hld-import",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
		padding("var(--space-4)"),
		marginTop("var(--space-3)"),
		borderRadius("var(--radius)"),
		border("var(--border-hairline)"),
		background("var(--surface)"),
	)
	rule(".hld-import-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
	)
	rule(".hld-import-ctrl",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		maxWidth("18rem"),
	)
	rule(".hld-import-text",
		width("100%"),
		fontFamily("var(--font-mono)"),
		fontSize("var(--font-size-xs)"),
	)
	rule(".hld-import-table",
		width("100%"),
		borderCollapse("collapse"),
		fontSize("var(--font-size-xs)"),
	)
	rule(".hld-import-table th, .hld-import-table td",
		textAlign("left"),
		padding("var(--space-1) var(--space-2)"),
		borderBottom("var(--border-hairline)"),
	)
	// The action tag is the column a reader scans, so it is the only coloured
	// thing in the table — an add and an update must be distinguishable at a
	// glance, and a skip must not shout.
	rule(".hld-import-tag",
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-xs)"),
		whiteSpace("nowrap"),
		border("var(--border-hairline)"),
	)
	rule(".hld-import-add",
		color("var(--accent)"),
		borderColor("var(--accent)"),
	)
	rule(".hld-import-update",
		color("var(--text)"),
	)
	rule(".hld-import-skip",
		color("var(--text-faint)"),
	)
	rule(".hld-import-map",
		margin("0"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
	)
	rule(".hld-import-entry",
		marginTop("var(--space-2)"),
	)

	// ─── C380: the imported benchmark comparison ─────────────────────────────
	rule(".invest-bench",
		marginTop("var(--space-3)"),
		paddingTop("var(--space-3)"),
		borderTop("var(--border-dashed)"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	// The verdict is the point of the panel, so it is the only line with weight.
	rule(".invest-bench-read",
		margin("0"),
		fontSize("var(--font-size-lg)"),
	)
	rule(".invest-bench-ahead",
		color("var(--accent)"),
	)
	rule(".invest-bench-behind",
		color("var(--text-dim)"),
	)
	rule(".invest-bench-actions",
		display("flex"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
	)
	rule(".invest-bench-form",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		padding("var(--space-3)"),
		borderRadius("var(--radius)"),
		border("var(--border-hairline)"),
		background("var(--surface)"),
	)
	rule(".invest-bench-ctrl",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		maxWidth("18rem"),
	)
	rule(".invest-bench-text",
		width("100%"),
		fontFamily("var(--font-mono)"),
		fontSize("var(--font-size-xs)"),
	)

	// ─── E3: the contradiction strip ─────────────────────────────────────────
	// It appears only when something is actually wrong, so it is allowed to be
	// visible — but it is a report, not an alarm: the severity dot carries the
	// tone and the text stays readable.
	rule(".contra-strip",
		marginTop("var(--space-3)"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius)"),
		border("var(--border-hairline)"),
		background("var(--surface)"),
	)
	rule(".contra-head",
		display("flex"),
		alignItems("baseline"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
		marginBottom("var(--space-2)"),
	)
	rule(".contra-title",
		fontSize("var(--font-size-xs)"),
		textTransform("uppercase"),
		letterSpacing("0.04em"),
		color("var(--text-dim)"),
	)
	rule(".contra-rows",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".contra-row",
		display("flex"),
		flexWrap("wrap"),
		alignItems("baseline"),
		gap("var(--space-2)"),
		paddingLeft("var(--space-3)"),
		borderLeft("3px solid var(--border)"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".contra-critical",
		borderLeftColor("var(--danger, var(--warn, var(--text)))"),
	)
	rule(".contra-warning",
		borderLeftColor("var(--warn, var(--text-dim))"),
	)
	rule(".contra-notice",
		borderLeftColor("var(--border)"),
	)
	rule(".contra-text",
		color("var(--text)"),
	)
	// "How wrong is it" is the reader's first question, so the delta reads as a
	// figure rather than as part of the sentence.
	rule(".contra-delta",
		fontVariantNumeric("tabular-nums"),
		color("var(--text-dim)"),
	)

	// ─── LF-8: the unfinished-work line ──────────────────────────────────────
	// Chores, not errors, so it reads quietly beside the integrity findings.
	rule(".data-hygiene",
		display("flex"),
		flexWrap("wrap"),
		alignItems("baseline"),
		gap("var(--space-2)"),
		margin("var(--space-2) 0 var(--space-2)"),
	)

	// ─── LF-7: bills + recurring as a month grid ─────────────────────────────
	rule(".rhy-cal-head",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		marginBottom("var(--space-2)"),
	)
	rule(".rhy-cal-entry",
		display("flex"),
	)
	// The day marker carries STATE, not just presence: an overdue day and a
	// settled day are opposite readings, and one neutral dot for both costs a
	// click to interpret.
	rule(".rhy-cal-dot",
		display("block"),
		marginTop("var(--space-1)"),
		fontSize("var(--font-size-xs)"),
		lineHeight("1.2"),
		color("var(--text-dim)"),
		whiteSpace("nowrap"),
		overflow("hidden"),
		textOverflow("ellipsis"),
	)
	rule(".rhy-cal-dot.is-paid",
		color("var(--text-faint)"),
		textDecoration("line-through"),
	)
	rule(".rhy-cal-dot.is-overdue",
		color("var(--warn, var(--text))"),
		fontWeight("var(--font-weight-semibold)"),
	)

	// ─── DP1: the overdue break in the agenda ────────────────────────────────
	// It is a heading like the month labels beside it, not an alarm — the rows
	// under it already carry their own OVERDUE pills, and a loud divider would
	// double the shouting.
	rule(".rhy-ag-month.rhy-ag-overdue",
		color("var(--warn, var(--text-dim))"),
	)

	// ─── DP-F5a/b: empty-lane add, and the seeded-day subtitle ───────────────
	rule(".tdb-empty",
		display("flex"),
		flexDirection("column"),
		alignItems("center"),
		gap("var(--space-1)"),
	)
	// The seeded day is a statement of context, not a field label, so it reads
	// above the form rather than inside it.
	rule(".tc-seeded-day",
		margin("0 0 var(--space-2)"),
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
	)

	// ─── DP-F5c: what "Save as template" actually snapshots ──────────────────
	rule(".txt-save-row",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-2)"),
	)

	// ─── FP-T1a/T1b: the retirement card ─────────────────────────────────────
	rule(".retire-inputs",
		display("grid"),
		gridTemplateColumns("repeat(auto-fit, minmax(9rem, 1fr))"),
		gap("var(--space-3)"),
		margin("var(--space-3) 0 var(--space-3)"),
	)
	rule(".retire-field",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	// The real-dollar figure is the headline; everything else supports it.
	rule(".retire-headline",
		margin("0"),
		fontSize("var(--font-size-xl)"),
	)
	rule(".retire-read",
		margin("var(--space-2) 0 0"),
		fontSize("var(--font-size-md)"),
	)
	// Running out is the one reading here that should raise its voice; lasting is
	// stated calmly, because a good answer does not need emphasis to be believed.
	rule(".retire-short",
		color("var(--warn, var(--text))"),
	)
	rule(".retire-ok",
		color("var(--text)"),
	)

	// ─── FP-T1c: the return reading under the growth chart ───────────────────
	rule(".inv-returns",
		margin("var(--space-3) 0 0"),
		paddingTop("var(--space-3)"),
		borderTop("var(--border-hairline)"),
	)
	rule(".inv-return-line",
		margin("var(--space-1) 0"),
		fontSize("var(--font-size-lg)"),
	)

	// ─── FP-T2a: the amortization schedule table ─────────────────────────────
	// Capped and scrollable: a 30-year mortgage is 360 rows, and a table that
	// pushes everything below it off the page is not a disclosure, it is a
	// takeover.
	rule(".loan-sched-wrap",
		marginTop("var(--space-3)"),
		maxHeight("22rem"),
		overflowY("auto"),
		overflowX("auto"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-md)"),
		padding("var(--space-2) var(--space-3)"),
	)
	rule(".loan-sched",
		width("100%"),
		borderCollapse("collapse"),
		fontSize("var(--font-size-sm)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".loan-sched th",
		textAlign("right"),
		position("sticky"),
		top("0"),
		background("var(--surface, var(--bg))"),
		padding("var(--space-1) var(--space-2)"),
		color("var(--text-dim)"),
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".loan-sched td",
		textAlign("right"),
		padding("var(--space-1) var(--space-2)"),
		whiteSpace("nowrap"),
	)
	rule(".loan-sched th:first-child, .loan-sched td:first-child",
		textAlign("left"),
	)

	// ─── FP-T1d: purchase history + the sale form ────────────────────────────
	rule(".lot-wrap",
		marginTop("var(--space-2)"),
	)
	rule(".lot-panel",
		marginTop("var(--space-2)"),
		padding("var(--space-2) var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-md)"),
	)
	rule(".lot-row",
		display("grid"),
		gridTemplateColumns("7rem 5rem 7rem 1fr auto"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-1) 0"),
		fontSize("var(--font-size-sm)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".lot-add",
		display("grid"),
		gridTemplateColumns("repeat(auto-fit, minmax(8rem, 1fr))"),
		alignItems("end"),
		gap("var(--space-2)"),
		marginTop("var(--space-2)"),
	)
	rule(".sell-form",
		display("grid"),
		gridTemplateColumns("repeat(auto-fit, minmax(9rem, 1fr))"),
		gap("var(--space-2)"),
		marginTop("var(--space-3)"),
		padding("var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-md)"),
	)
	// The preview and the actions span the whole form: the consequence of the
	// choice above should not sit in a column beside it.
	rule(".sell-preview, .sell-actions",
		gridColumn("1 / -1"),
	)
	rule(".sell-actions",
		display("flex"),
		gap("var(--space-2)"),
	)
	rule(".sell-gain",
		margin("0"),
		fontSize("var(--font-size-lg)"),
	)

	// ─── FP-T1f: the income recorder ─────────────────────────────────────────
	rule(".income-wrap",
		marginTop("var(--space-2)"),
	)
	rule(".income-form",
		display("grid"),
		gridTemplateColumns("repeat(auto-fit, minmax(8rem, 1fr))"),
		alignItems("end"),
		gap("var(--space-2)"),
		marginTop("var(--space-2)"),
		padding("var(--space-2)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-md)"),
	)

	// ─── FP-T1e: the business-and-tax section ────────────────────────────────
	rule(".tax-block",
		marginTop("var(--space-4)"),
	)
	rule(".tax-table",
		width("100%"),
		borderCollapse("collapse"),
		fontSize("var(--font-size-sm)"),
		fontVariantNumeric("tabular-nums"),
		marginTop("var(--space-2)"),
	)
	rule(".tax-table th",
		textAlign("left"),
		padding("var(--space-1) var(--space-2)"),
		color("var(--text-dim)"),
		fontWeight("var(--font-weight-medium)"),
		borderBottom("var(--border-hairline)"),
	)
	rule(".tax-table td",
		padding("var(--space-1) var(--space-2)"),
		verticalAlign("top"),
	)
	// Amounts right-align so a column of figures can be read down; the line code
	// and the description stay left.
	rule(".tax-table th:nth-child(3), .tax-table td:nth-child(3)",
		textAlign("right"),
		whiteSpace("nowrap"),
	)
	rule(".tax-table tfoot td",
		borderTop("var(--border-hairline)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".tax-inputs",
		display("grid"),
		gridTemplateColumns("repeat(auto-fit, minmax(10rem, 1fr))"),
		gap("var(--space-3)"),
		margin("var(--space-2) 0 var(--space-3)"),
	)

	// ─── FP-T3c: the debt-acceleration comparisons ───────────────────────────
	rule(".accel-block",
		marginTop("var(--space-4)"),
		paddingTop("var(--space-3)"),
		borderTop("var(--border-hairline)"),
	)
	rule(".accel-block:first-of-type",
		borderTop("none"),
		paddingTop("0"),
	)
	rule(".accel-inputs",
		display("grid"),
		gridTemplateColumns("repeat(auto-fit, minmax(9rem, 1fr))"),
		gap("var(--space-3)"),
		margin("var(--space-2) 0 var(--space-3)"),
	)
	rule(".accel-head",
		marginBottom("var(--space-1)"),
	)

	// ─── FP-T3d: printing from the dark theme ────────────────────────────────
	//
	// Browsers drop background colours when printing but KEEP the text colour. In
	// the dark theme that is near-white text on a white page: a report that looks
	// perfect on screen and comes out of the printer blank. The tokens are forced
	// to light values here so a printed page is readable whatever theme produced
	// it, and it is done on the tokens rather than on elements so every component
	// that already reads them follows without knowing about printing.
	rawBlock(`@media print{
  :root, :root[data-theme="dark"], :root[data-theme="light"]{
    --bg:#ffffff; --surface:#ffffff; --card:#ffffff;
    --text:#111111; --text-dim:#444444; --text-faint:#666666;
    --border:#cccccc; --accent:#1a4d8f;
  }
  body{background:#ffffff !important; color:#111111 !important;}
  .rpta-sec, .tax-block, .accel-block{break-inside:avoid-page;}
  .tax-table thead, .loan-sched thead{display:table-header-group;}
  .tax-table tr, .loan-sched tr, .lot-row{break-inside:avoid; page-break-inside:avoid;}
}`)

	// ─── WF9: projected closing balance on the bills calendar ────────────────
	rule(".cal-bal",
		display("block"),
		marginTop("auto"),
		fontSize("var(--font-size-xs)"),
		fontVariantNumeric("tabular-nums"),
		color("var(--text-faint)"),
		whiteSpace("nowrap"),
		overflow("hidden"),
		textOverflow("ellipsis"),
	)
	// A day that ends in the red is the one thing on this grid somebody has to
	// act on, so it is the only thing that raises its voice.
	rule(".cal-bal.is-short",
		color("var(--text-down, #dc2626)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".cal-cell.short",
		background("color-mix(in srgb, var(--text-down, #dc2626) 8%, transparent)"),
	)

	// ─── WF10: the money-per-year comparison ─────────────────────────────────
	rule(".alloc-marginal-row",
		display("grid"),
		gridTemplateColumns("1fr auto auto"),
		alignItems("baseline"),
		gap("var(--space-3)"),
		padding("var(--space-1) 0"),
		borderBottom("var(--border-hairline)"),
	)
	rule(".alloc-marginal-row:last-child",
		borderBottom("none"),
	)
	rule(".alloc-marginal-name",
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".alloc-marginal-list",
		marginTop("var(--space-2)"),
		fontVariantNumeric("tabular-nums"),
	)

}
