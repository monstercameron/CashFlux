// SPDX-License-Identifier: MIT

package styles

// registerAnnualGridSurface emits the BG9 annual budget grid: a categories × 12-months
// plan-vs-actual matrix. The design goal is scannability — hairline row dividers in a
// bordered scroll frame, a clear actual-over-plan hierarchy per cell, an accent-banded
// current-month column, and a faint red wash on overspent cells (a heatmap-lite read).
// Sticky header row, first column, and footer keep the labels and totals in view while
// scrolling. Theme tokens only.
func registerAnnualGridSurface() {
	rule(".budget-annualgrid",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
	)
	// Header: the section toggle on the left, the year stepper on the right.
	//
	// The `.budget-fold-*` aliases carry the same rules for any other collapsible
	// section on this surface (currently Savings & investments), so the two folds
	// that close the /budgets page share one visual language rather than each
	// inventing a disclosure control. Aliases, not copies — restyle here and both
	// move together.
	rule(".budget-annualgrid-head, .budget-fold-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
	)
	// The toggle reads as a full-width collapsible-section header, not a stray button:
	// a rotating disclosure caret, the title, and a right-aligned hint of what it opens.
	rule(".budget-annualgrid-toggle, .budget-fold-toggle",
		prop("appearance", "none"),
		fontFamily("inherit"),
		cursor("pointer"),
		flex("1 1 auto"),
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-2) var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--bg-elev) 40%, transparent)"),
		color("var(--text)"),
		textAlign("left"),
		transition("border-color var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".budget-annualgrid-toggle:hover, .budget-fold-toggle:hover",
		borderColor("var(--text-dim)"),
		background("color-mix(in srgb, var(--bg-elev) 65%, transparent)"),
	)
	rule(".budget-annualgrid-toggle:focus-visible, .budget-fold-toggle:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)
	// The disclosure caret points right when closed, rotates down when open.
	rule(".budget-annualgrid-caret, .budget-fold-caret",
		display("inline-flex"),
		flexShrink("0"),
		color("var(--text-dim)"),
		transition("transform var(--motion-fast) var(--ease-standard)"),
	)
	rule(".budget-annualgrid-caret.is-open, .budget-fold-caret.is-open",
		transform("rotate(90deg)"),
	)
	rule(".budget-annualgrid-toggle-label, .budget-fold-toggle-label",
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".budget-annualgrid-toggle-hint, .budget-fold-toggle-hint",
		marginLeft("auto"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-sm)"),
		whiteSpace("nowrap"),
	)
	rule(".budget-annualgrid-year",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".budget-annualgrid-yearlabel",
		minWidth("3rem"),
		textAlign("center"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-lg)"),
		prop("font-variant-numeric", "tabular-nums"),
		color("var(--text)"),
	)

	// Bordered scroll frame so the matrix reads as one contained object.
	rule(".budget-annualgrid-scroll",
		overflowX("auto"),
		maxWidth("100%"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		scrollbarWidth("thin"),
	)
	rule(".budget-annualgrid-table",
		// separate (not collapse) so sticky cells keep their borders and backgrounds.
		prop("border-collapse", "separate"),
		prop("border-spacing", "0"),
		width("max-content"),
		minWidth("100%"),
		fontSize("var(--font-size-sm)"),
		prop("font-variant-numeric", "tabular-nums"),
	)

	// --- header row ---------------------------------------------------------------
	rule(".budget-annualgrid-table thead th",
		position("sticky"),
		top("0"),
		zIndex("3"),
		background("var(--bg-elev)"),
		padding("var(--space-2) var(--space-3)"),
		textAlign("right"),
		whiteSpace("nowrap"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.05em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
		borderBottom("var(--border-hairline)"),
	)
	// The top-left corner: sticky on BOTH axes, above everything, left-aligned.
	rule(".budget-annualgrid-corner",
		position("sticky"),
		left("0"),
		zIndex("5"),
		background("var(--bg-elev)"),
		textAlign("left"),
		borderRight("var(--border-hairline)"),
	)

	// --- body rows ----------------------------------------------------------------
	// Sticky first column: the budget name, on the card surface so it reads as a label
	// rail distinct from the data.
	rule(".budget-annualgrid-rowhead",
		position("sticky"),
		left("0"),
		zIndex("2"),
		background("var(--bg-card)"),
		padding("var(--space-2) var(--space-3)"),
		textAlign("left"),
		whiteSpace("nowrap"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		borderRight("var(--border-hairline)"),
		borderBottom("var(--border-subtle-line)"),
	)
	rule(".budget-annualgrid-td",
		padding("var(--space-1) var(--space-3)"),
		textAlign("right"),
		whiteSpace("nowrap"),
		borderBottom("var(--border-subtle-line)"),
	)
	// Row hover aids horizontal scanning across a wide year.
	rule(".budget-annualgrid-tr:hover .budget-annualgrid-td",
		background("var(--hover)"),
	)
	rule(".budget-annualgrid-tr:hover .budget-annualgrid-rowhead",
		background("color-mix(in srgb, var(--hover) 60%, var(--bg-card))"),
	)

	// --- current-month accent band ------------------------------------------------
	rule(".budget-annualgrid-th.is-current",
		color("var(--accent)"),
		background("color-mix(in srgb, var(--accent) 14%, var(--bg-elev))"),
	)
	rule(".budget-annualgrid-td.is-current",
		background("color-mix(in srgb, var(--accent) 6%, transparent)"),
	)
	rule(".budget-annualgrid-tr:hover .budget-annualgrid-td.is-current",
		background("color-mix(in srgb, var(--accent) 12%, var(--hover))"),
	)

	// --- overspent cells (heatmap-lite) — defined AFTER is-current so it wins ------
	rule(".budget-annualgrid-td.is-over",
		background("color-mix(in srgb, var(--down, #d8716f) 10%, transparent)"),
	)
	rule(".budget-annualgrid-td.is-over .budget-annualgrid-actual",
		color("var(--down, #d8716f)"),
	)

	// --- the Total column + row (divider + emphasis) ------------------------------
	rule(".budget-annualgrid-th.is-total, .budget-annualgrid-td.is-total",
		borderLeft("var(--border-hairline)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	// Footer: sticky totals row.
	rule(".budget-annualgrid-table tfoot td, .budget-annualgrid-table tfoot th",
		position("sticky"),
		bottom("0"),
		zIndex("3"),
		background("var(--bg-elev)"),
		padding("var(--space-2) var(--space-3)"),
		textAlign("right"),
		whiteSpace("nowrap"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		borderTop("var(--border-hairline)"),
	)
	rule(".budget-annualgrid-corner.is-foot",
		zIndex("5"),
		textAlign("left"),
	)

	// --- the plan-vs-actual cell --------------------------------------------------
	rule(".budget-annualgrid-cell",
		display("flex"),
		flexDirection("column"),
		alignItems("flex-end"),
		gap("0"),
		width("100%"),
		padding("var(--space-1) var(--space-1)"),
		border("0"),
		background("transparent"),
		color("inherit"),
		font("inherit"),
		cursor("pointer"),
		borderRadius("var(--radius-sm)"),
	)
	rule(".budget-annualgrid-cell:hover",
		background("color-mix(in srgb, var(--accent) 14%, transparent)"),
	)
	rule(".budget-annualgrid-cell:focus-visible",
		prop("outline", "2px solid var(--accent)"),
		prop("outline-offset", "-2px"),
	)
	// Actual is the primary figure; plan rides beneath it, smaller and quiet.
	rule(".budget-annualgrid-actual",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		lineHeight("1.15"),
		prop("font-variant-numeric", "tabular-nums"),
	)
	rule(".budget-annualgrid-plan",
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
		lineHeight("1.1"),
		prop("font-variant-numeric", "tabular-nums"),
	)

	// The W6 forward-planning layer (future wash, projected figures, income
	// scenario bar, underfunded highlight, legend) is emitted right after the base
	// grid so its overlapping rules win. Kept in its own file (rules_annualgridplan.go).
	registerAnnualGridPlanSurface()
}
