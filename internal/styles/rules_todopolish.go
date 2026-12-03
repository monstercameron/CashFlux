// SPDX-License-Identifier: MIT

package styles

// registerTodoPolish styles the redesigned To-do hub: URL-driven sliding tab
// header, StatusHero completion bar, single-row command strip, quick-view count
// badges, and the collapsible "Suggested for you" card. Uses canonical theme
// and motion tokens only (zero hardcoded hex colors).
func registerTodoPolish() {
	// --- Hub header: sliding TabStrip + concise one-line job caption ----------
	rule(".todo-hub-header",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".todo-tab-job",
		margin("0"),
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
		lineHeight("1.45"),
	)

	// --- StatusHero completion progress bar ----------------------------------
	rule(".todo-progress-track",
		position("relative"),
		width("100%"),
		maxWidth("26rem"),
		height("6px"),
		marginTop("var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--text) 10%, transparent)"),
		overflow("hidden"),
	)
	rule(".todo-progress-fill",
		height("100%"),
		borderRadius("var(--radius-pill)"),
		background("var(--accent)"),
		transition("width var(--reveal-duration) var(--reveal-var(--ease-standard))"),
	)

	// --- Command strip card (quick lens + search + filters + views/tools) ----
	rule(".todo-cmdbar-card",
		padding("var(--space-3) var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-card)"),
	)
	rule(".todo-cmdbar-card .filter-toolbar",
		margin("0"),
	)
	rule(".todo-cmdbar-card .filter-toolbar-primary",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
	)
	rule(".todo-cmdbar-card .filter-toolbar-primary .fctrl-search",
		flex("1 1 14rem"),
		minWidth("10rem"),
	)
	rule(".todo-cmdbar-card .filter-chips",
		marginTop("var(--space-3)"),
		marginBottom("0"),
	)
	rule(".todo-cmdbar-card .filter-inline-panel",
		marginTop("var(--space-3)"),
		marginBottom("0"),
	)
	rule(".todo-cmdbar-card .todo-filter-panel",
		width("100%"),
		display("flex"),
		flexDirection("column"),
		gap("var(--gap-item)"),
	)
	rule(".todo-cmdbar-card .todo-filter-fields",
		width("100%"),
		display("grid"),
		gridTemplateColumns("repeat(auto-fit, minmax(11.5rem, 1fr))"),
		gap("var(--gap-item)"),
	)
	rule(".todo-filter-field",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		minWidth("0"),
	)
	rule(".todo-filter-label",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		textTransform("uppercase"),
		letterSpacing("0.05em"),
		color("var(--text-dim)"),
	)
	rule(".todo-filter-field .field",
		width("100%"),
		minWidth("0"),
	)
	rule(".todo-cmdbar-card .todo-filter-row",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		paddingTop("var(--space-2)"),
		borderTop("1px solid color-mix(in srgb, var(--border) 65%, transparent)"),
	)
	rule(".todo-cmdbar",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
		marginBottom("0"),
	)
	rule(".todo-cmdbar .cmdbar-row",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		minWidth("0"),
		flexWrap("wrap"),
	)
	rule(".todo-cmdbar .cmdbar-top .todo-ctrl-search",
		flex("1 1 auto"),
		maxWidth("none"),
		minWidth("8rem"),
	)
	rule(".todo-cmdbar .cmdbar-actions",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		marginLeft("auto"),
		flex("none"),
	)
	rule(".todo-cmdbar .cmdbar-views",
		flexWrap("wrap"),
	)
	rule(".todo-cmdbar .cmdbar-filters",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		justifyContent("flex-end"),
		gap("var(--space-2)"),
		marginLeft("auto"),
	)

	// Quick-view segmented count badges (e.g. "Overdue 9").
	rule(".tvw-btn .tvw-count",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		minWidth("1.15rem"),
		marginLeft("var(--space-1)"),
		padding("0 var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1.4"),
		background("color-mix(in srgb, var(--text) 12%, transparent)"),
		color("var(--text)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".tvw-btn.is-overdue .tvw-count",
		background("color-mix(in srgb, var(--danger) 20%, transparent)"),
		color("var(--danger)"),
	)

	// --- "Suggested for you" collapsible card (aligned with .cf-disclosure-card) ---
	rule(".todo-suggest",
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-card)"),
		overflow("hidden"),
		transition("var(--card-transition)"),
	)
	rule(".todo-suggest:hover",
		borderColor("color-mix(in srgb, var(--accent) 30%, var(--border))"),
	)
	rule(".todo-suggest-head",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		width("100%"),
		padding("var(--space-3) var(--space-4)"),
		background("transparent"),
		border("0"),
		color("var(--text)"),
		cursor("pointer"),
		textAlign("left"),
		transition("var(--card-transition)"),
	)
	rule(".todo-suggest-head:hover",
		background("color-mix(in srgb, var(--bg-elev) 45%, transparent)"),
	)
	rule(".todo-suggest-icon",
		color("var(--accent)"),
	)
	rule(".todo-suggest-title-wrap",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		flex("1 1 auto"),
		minWidth("0"),
	)
	rule(".todo-suggest-heading",
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-md)"),
		color("var(--text)"),
	)
	rule(".todo-suggest-sub",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".todo-suggest-caret",
		color("var(--text-dim)"),
		flexShrink("0"),
		transition("transform var(--reveal-duration) var(--reveal-var(--ease-standard))"),
	)
	rule(".todo-suggest-head[aria-expanded=\"true\"] .todo-suggest-caret",
		transform("rotate(90deg)"),
	)
	rule(".todo-suggest-body",
		display("flex"),
		flexDirection("column"),
		gap("var(--gap-item)"),
		padding("var(--space-3) var(--space-4) var(--space-4)"),
		borderTop("1px solid color-mix(in srgb, var(--border) 75%, transparent)"),
	)
	rule(".todo-suggest-row",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-3)"),
		padding("var(--space-2) var(--space-3)"),
		borderRadius("var(--radius)"),
		border("var(--border-hairline)"),
		background("color-mix(in srgb, var(--bg-elev) 36%, var(--bg-card))"),
	)
	rule(".todo-suggest-row-title",
		flex("1 1 14rem"),
		minWidth("0"),
		fontSize("var(--font-size-sm)"),
		color("var(--text)"),
	)
	rule(".todo-suggest-row-actions",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		flexShrink("0"),
	)

	// --- Task compose / edit flip modal (.tc inside FlushBody FlipPanel) -----
	// FlushBody removes default body padding so .tc fills the panel edge-to-edge
	// with zero negative-margin hacks and a pinned footer.
	rule(".set-body-flush .tc",
		margin("0"),
		height("100%"),
	)
	rule(".tc-main",
		gridTemplateColumns("1.15fr 1fr"),
	)
	rule(".tc-write, .tc-rail",
		prop("overscroll-behavior", "contain"),
	)
	rule(".tc-write.p-high",
		boxShadow("var(--rail-danger)"),
	)
	rule(".tc-edit-bar",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
	)
	rule(".tc-edit-bar .cf-pill",
		padding("var(--space-1) var(--space-3)"),
		fontWeight("var(--font-weight-semibold)"),
		border("1px solid color-mix(in srgb, currentColor 28%, transparent)"),
		background("color-mix(in srgb, currentColor 12%, transparent)"),
	)
	rule(".tc-notes-wrap",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		flex("1 1 auto"),
		minHeight("0"),
	)
	rule(".tc-rail",
		gap("var(--gap-panel)"),
		padding("var(--space-4) var(--space-5)"),
	)
	rule(".tc-rail-pair",
		display("grid"),
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		gap("var(--gap-item)"),
	)
	rule(".tc-rail-pair .field",
		paddingLeft("var(--space-3)"),
		paddingRight("var(--space-5)"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".tc-rail-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		textTransform("uppercase"),
		letterSpacing("0.05em"),
		color("var(--text-dim)"),
	)
	rule(".task-seg-btn.p-high .task-seg-dot",
		background("var(--danger)"),
	)
	rule(".task-seg-btn.is-active",
		background("var(--bg-card)"),
		border("1px solid color-mix(in srgb, var(--accent) 42%, var(--border))"),
		color("var(--text)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".task-seg-btn.p-high.is-active",
		borderColor("color-mix(in srgb, var(--danger) 50%, var(--border))"),
	)
	rule(".tc-foot",
		padding("var(--space-3) var(--space-5)"),
	)
	rule(".tc-foot-left",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		flex("1 1 auto"),
		minWidth("0"),
	)
	rule(".tc-del-btn",
		background("transparent"),
		color("var(--danger)"),
		borderColor("color-mix(in srgb, var(--danger) 36%, transparent)"),
	)
	rule(".tc-del-btn:hover",
		background("color-mix(in srgb, var(--danger) 14%, transparent)"),
		borderColor("color-mix(in srgb, var(--danger) 58%, transparent)"),
		color("var(--danger)"),
	)
	ruleMedia("(max-width: 680px)", ".tc-main",
		gridTemplateColumns("1fr"),
		overflowY("auto"),
	)
	ruleMedia("(max-width: 680px)", ".tc-rail",
		borderLeft("0"),
		borderTop("var(--border-hairline)"),
	)
}
