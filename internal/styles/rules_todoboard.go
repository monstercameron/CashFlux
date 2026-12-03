// SPDX-License-Identifier: MIT

package styles

// registerTodoBoardSurface emits the chrome for the to-do BOARD (kanban) view:
// a horizontally-scrolling row of column cards, each with a header (title +
// count) and a stack of task cards. Registered by the styles installer AFTER the
// generated defaults, so same-selector rules here win. All selectors are prefixed
// `.tdb-` so the board's styles never collide with the list/calendar views. Colours
// use ONLY the theme tokens (var(--text)/(--border)/(--bg-card)/(--bg-elev)/--accent)
// so the board reads correctly in both light and dark themes.
func registerTodoBoardSurface() {
	const (
		hair  = "1px solid color-mix(in srgb, var(--border) 60%, transparent)"
		quiet = "color-mix(in srgb, var(--text) 60%, transparent)"
		faint = "color-mix(in srgb, var(--text) 40%, transparent)"
	)

	// --- The board: a horizontal, scrollable flex row of columns ------------------
	rule(".tdb-wrap",
		display("flex"),
		flexDirection("row"),
		alignItems("flex-start"),
		gap("var(--space-4)"),
		overflowX("auto"),
		padding("var(--space-1) var(--space-1) var(--space-4)"),
	)

	// --- A column card ------------------------------------------------------------
	// Lanes SHARE the full canvas width (flex-grow) instead of parking at a fixed
	// 260–320px: the status board has only two lanes, and fixed-width lanes left
	// ~45% of the pane as dead space (UI/UX review task #28). The 260px basis
	// still forces a horizontal scroll on genuinely narrow panes.
	rule(".tdb-col",
		display("flex"),
		flexDirection("column"),
		flex("1 1 280px"),
		minWidth("260px"),
		gap("var(--space-3)"),
		padding("var(--space-4) var(--space-3) var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--bg-elev) 45%, transparent)"),
	)
	// Column header: the title on the left, a count pill trailing.
	rule(".tdb-col-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
		paddingBottom("var(--space-2)"),
		borderBottom(hair),
	)
	rule(".tdb-col-title",
		minWidth("0"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-md)"),
		letterSpacing("0.01em"),
		color("var(--text)"),
	)
	rule(".tdb-count",
		flexShrink("0"),
		minWidth("1.4rem"),
		prop("text-align", "center"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--text) 10%, transparent)"),
		color(quiet),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
	)

	// The task-card stack within a column.
	// QA CF-17: a 37-task lane made the whole page one very long scroll — the
	// column body now scrolls INSIDE the card (capped to a screenful), so the
	// board stays a board at any task count.
	rule(".tdb-col-body",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		maxHeight("min(62vh, 640px)"),
		overflowY("auto"),
		paddingRight("var(--space-1)"),
	)
	rule(".tdb-empty",
		padding("var(--space-4) var(--space-2)"),
		color(faint),
		fontSize("var(--font-size-sm)"),
		prop("text-align", "center"),
	)

	// --- A task card --------------------------------------------------------------
	rule(".tdb-card",
		position("relative"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		padding("var(--space-3) var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-card)"),
		cursor("pointer"),
		transition("border-color var(--motion-base) var(--ease-standard), background var(--motion-base) var(--ease-standard), box-shadow var(--motion-base) var(--ease-standard), transform var(--motion-base) var(--ease-standard)"),
	)
	rule(".tdb-card:hover",
		borderColor("color-mix(in srgb, var(--accent) 35%, var(--border))"),
		background("color-mix(in srgb, var(--bg-card) 88%, var(--accent))"),
		boxShadow("0 1px 3px color-mix(in srgb, var(--text) 12%, transparent)"),
		transform("translateY(-1px)"),
	)
	rule(".tdb-card:focus-visible",
		prop("outline", "2px solid var(--accent)"),
		prop("outline-offset", "2px"),
	)
	// Top row of a card: the priority dot leads the title.
	rule(".tdb-card-top",
		display("flex"),
		alignItems("flex-start"),
		gap("var(--space-2)"),
	)
	rule(".tdb-card-title",
		flex("1 1 auto"),
		minWidth("0"),
		color("var(--text)"),
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-medium)"),
		lineHeight("1.3"),
	)
	// A struck-through, dimmed title once the task is done.
	rule(".tdb-card.is-done .tdb-card-title",
		color(quiet),
		prop("text-decoration", "line-through"),
	)

	// The priority dot — a small round chip that encodes priority by HUE (not an
	// opacity ramp), matching the calendar chips exactly so "medium" reads the same
	// on both surfaces: high = danger, medium = accent, low = faint text-mix.
	rule(".tdb-prio-dot",
		flexShrink("0"),
		width("9px"),
		height("9px"),
		marginTop("var(--space-1)"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--text) 28%, transparent)"),
	)
	rule(".tdb-prio-dot[data-prio=\"high\"]",
		background("var(--danger)"),
	)
	rule(".tdb-prio-dot[data-prio=\"med\"]",
		background("var(--accent)"),
	)
	rule(".tdb-prio-dot[data-prio=\"low\"]",
		background("color-mix(in srgb, var(--text) 28%, transparent)"),
	)

	// Card footer: the due chip on the left, the "Next" advance affordance trailing.
	rule(".tdb-card-foot",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
	)
	rule(".tdb-due",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--text) 8%, transparent)"),
		color(quiet),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		fontVariantNumeric("tabular-nums"),
		whiteSpace("nowrap"),
	)
	// An overdue due chip reads as urgent via the shared danger token — never the
	// accent (which is the app's "selected/branded" colour, not a warning).
	rule(".tdb-due.is-overdue",
		background("color-mix(in srgb, var(--danger) 16%, transparent)"),
		color("var(--danger)"),
		fontWeight("var(--font-weight-semibold)"),
	)

	// The one-click "advance to next column" affordance.
	rule(".tdb-next",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		marginLeft("auto"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		border("var(--border-hairline)"),
		background("transparent"),
		color(quiet),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		cursor("pointer"),
		transition("border-color var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".tdb-next:hover",
		borderColor("color-mix(in srgb, var(--accent) 50%, var(--border))"),
		color("var(--accent)"),
		background("color-mix(in srgb, var(--accent) 10%, transparent)"),
	)
	// Every card repeating its own "Done" pill read as noise ×37 (task #28): the
	// affordance now appears on the card you're on (hover or keyboard focus) and
	// stays always-visible on touch, where there is no hover to reveal it.
	rule(".tdb-next",
		opacity("0"),
		transition("opacity var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".tdb-card:hover .tdb-next, .tdb-card:focus-within .tdb-next, .tdb-next:focus-visible",
		opacity("1"),
	)
	ruleMedia("(hover: none)", ".tdb-next",
		opacity("1"),
	)
}
