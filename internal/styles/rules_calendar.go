// SPDX-License-Identifier: MIT

package styles

// registerCalendarSurface emits the chrome for the reusable calendar primitive
// (internal/ui/calendar.go): a header nav row (prev / month-title / next), a
// weekday-label row, and a 7-column month grid of day cells. All selectors use a
// dedicated `.uical-` prefix so this shared primitive never collides with the
// existing transactions calendar (`.cal-cell`/`.txn-cal-cell`). Registered by the
// styles coordinator (do not touch install.go). Theme-token colours only
// (var(--text)/(--border)/(--bg-card)/(--bg-elev)/--accent); never
// var(--fg)/(--line)/(--dim)/(--faint) (undefined -> render dark).
func registerCalendarSurface() {
	// Shared tokens: a faint hairline and a calm hover wash derived from the theme.
	const (
		hair  = "1px solid var(--border)"
		wash  = "color-mix(in srgb, var(--bg-elev) 70%, transparent)"
		faint = "color-mix(in srgb, var(--text) 55%, transparent)"
	)

	// Root: a self-contained calendar block. A CSS var carries the cell min-height so
	// the compact variant can shrink every cell by overriding one value.
	rule(".uical",
		prop("--uical-cell-h", "78px"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		width("100%"),
		color("var(--text)"),
	)
	rule(".uical.is-compact",
		prop("--uical-cell-h", "40px"),
	)

	// Header: prev button, centered month/year title, next button.
	rule(".uical-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
	)
	rule(".uical-nav-btn",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		width("2rem"),
		height("2rem"),
		padding("0"),
		borderRadius("var(--radius-md)"),
		border(hair),
		background("var(--bg-card)"),
		color("var(--text)"),
		cursor("pointer"),
		transition("border-color var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".uical-nav-btn:hover:not(:disabled)",
		borderColor("color-mix(in srgb, var(--accent) 45%, var(--border))"),
		background(wash),
	)
	rule(".uical-nav-btn:disabled",
		opacity("var(--disabled-opacity)"),
		cursor("not-allowed"),
	)
	rule(".uical-nav-btn svg",
		width("1.05rem"),
		height("1.05rem"),
	)
	rule(".uical-title",
		flex("1 1 auto"),
		textAlign("center"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-lg)"),
		letterSpacing("-0.01em"),
		color("var(--text)"),
		whiteSpace("nowrap"),
	)

	// Weekday label row + the day grid share one 7-column template so headers line up
	// exactly over their columns.
	rule(".uical-weekdays",
		display("grid"),
		gridTemplateColumns("repeat(7, 1fr)"),
		gap("var(--space-1)"),
	)
	rule(".uical-weekday",
		prop("text-transform", "uppercase"),
		textAlign("center"),
		fontSize("var(--font-size-xs)"),
		letterSpacing("0.08em"),
		fontWeight("var(--font-weight-semibold)"),
		color(faint),
		padding("var(--space-1) 0"),
	)
	rule(".uical-grid",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".uical-week",
		display("grid"),
		gridTemplateColumns("repeat(7, 1fr)"),
		gap("var(--space-1)"),
	)

	// Day cell: a bordered card whose day number sits top-left and optional content
	// (badges/markers) stacks beneath. Buttons and static divs share the look.
	rule(".uical-cell",
		display("flex"),
		flexDirection("column"),
		alignItems("stretch"),
		gap("var(--space-1)"),
		minHeight("var(--uical-cell-h)"),
		padding("var(--space-2) var(--space-2)"),
		border(hair),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-card)"),
		color("var(--text)"),
		textAlign("left"),
		font("inherit"),
		cursor("default"),
		transition("border-color var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard), box-shadow var(--motion-fast) var(--ease-standard)"),
	)
	// Clickable cells (rendered as <button>) get a hover affordance + a keyboard ring.
	rule("button.uical-cell",
		cursor("pointer"),
	)
	rule("button.uical-cell:hover",
		borderColor("color-mix(in srgb, var(--accent) 45%, var(--border))"),
		background(wash),
	)
	rule("button.uical-cell:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)

	// Out-of-month padding days: dimmed and recessed so the anchored month reads first.
	rule(".uical-cell.is-out",
		background("transparent"),
		borderColor("color-mix(in srgb, var(--border) 55%, transparent)"),
		color(faint),
	)
	rule(".uical-cell.is-out .uical-daynum",
		color(faint),
		fontWeight("var(--font-weight-regular)"),
	)

	// Today: an accent ring (inset box-shadow so it doesn't shift layout).
	rule(".uical-cell.is-today",
		borderColor("var(--accent)"),
		boxShadow("inset 0 0 0 1px var(--accent)"),
	)
	rule(".uical-cell.is-today .uical-daynum",
		color("var(--accent)"),
	)

	// Selected: a filled accent wash + stronger border, distinct from the today ring
	// (both can apply at once — selected wins the fill, today keeps its ring).
	rule(".uical-cell.is-selected",
		borderColor("var(--accent)"),
		background("color-mix(in srgb, var(--accent) 16%, var(--bg-card))"),
	)
	rule("button.uical-cell.is-selected:hover",
		background("color-mix(in srgb, var(--accent) 24%, var(--bg-card))"),
	)

	// The day number chip and the optional content well beneath it.
	rule(".uical-daynum",
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1.1"),
		fontVariantNumeric("tabular-nums"),
		color("var(--text)"),
	)
	rule(".uical-daycontent",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
		marginTop("auto"),
		fontSize("var(--font-size-xs)"),
		color(faint),
	)
	rule(".uical-daycontent:empty",
		display("none"),
	)

	// Compact variant tightens padding + type so a date-picker footprint stays snug.
	rule(".uical.is-compact .uical-cell",
		padding("var(--space-1) var(--space-1)"),
		borderRadius("var(--radius-lg)"),
	)
	rule(".uical.is-compact .uical-daynum",
		fontSize("var(--font-size-xs)"),
	)
	rule(".uical.is-compact .uical-daycontent",
		fontSize("var(--font-size-xs)"),
	)
}
