// SPDX-License-Identifier: MIT

package styles

// registerR5E polishes the shared transaction direction control and the Edit
// category suggestion/action menu.
func registerR5E() {
	rule(".txn-dir-toggle > .txn-dir-option",
		minHeight("2.25rem"),
		flex("1 1 0"),
		transition("background-color var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".txn-shared-row",
		display("grid"),
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		gap("var(--space-3) var(--space-4)"),
		alignItems("start"),
		gridColumn("1 / -1"),
	)
	rule(".txn-shared-row .txn-dir-toggle",
		alignSelf("end"),
	)
	rule(".txn-dir-toggle > .txn-dir-option.is-pressed, .qa-grid .btn-group > [aria-pressed=\"true\"]",
		background("color-mix(in srgb, var(--accent) 16%, var(--bg-elev))"),
		borderColor("var(--accent)"),
		color("var(--text)"),
		fontWeight("var(--font-weight-semibold)"),
		boxShadow("inset 0 0 0 1px var(--accent)"),
	)
	rule(".txn-dir-toggle > .txn-dir-option.is-pressed:hover, .qa-grid .btn-group > [aria-pressed=\"true\"]:hover",
		background("color-mix(in srgb, var(--accent) 23%, var(--bg-elev))"),
		borderColor("var(--accent)"),
	)
	rule(".txn-dir-toggle > .txn-dir-option:focus-visible, .qa-grid .btn-group > [aria-pressed=\"true\"]:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)
	rule(".txn-edit-category-label",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		marginBottom("var(--space-2)"),
	)
	rule(".txn-edit-category-label .t-caption",
		margin("0"),
	)
	rule(".txn-edit-category-suggestion",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		minHeight("2rem"),
		padding("var(--space-1) var(--space-3)"),
		border("1px solid color-mix(in srgb, var(--accent) 55%, var(--border))"),
		borderRadius("var(--radius-sm)"),
		background("color-mix(in srgb, var(--accent) 9%, transparent)"),
		color("var(--accent)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		whiteSpace("nowrap"),
		cursor("pointer"),
	)
	rule(".txn-edit-category-suggestion:hover",
		background("color-mix(in srgb, var(--accent) 16%, transparent)"),
	)
	rule(".txn-edit-category-suggestion:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)
	rule(".txn-edit-row-actions",
		display("flex"),
		alignItems("center"),
		minHeight("2.25rem"),
	)
	rule(".txn-edit-category-field .txn-cat-new",
		width("2.25rem"),
		minWidth("2.25rem"),
		height("2.25rem"),
		padding("0"),
		justifyContent("center"),
	)
	rule(".txn-edit-danger",
		display("flex"),
		justifyContent("flex-start"),
		gridColumn("1 / -1"),
	)
	rule(".txn-edit-delete",
		minHeight("2.25rem"),
		padding("var(--space-1) var(--space-2)"),
		color("var(--money-negative)"),
		gap("var(--space-2)"),
		transition("background-color var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".txn-edit-delete:hover",
		color("var(--money-negative)"),
		background("color-mix(in srgb, var(--money-negative) 12%, transparent)"),
		borderColor("color-mix(in srgb, var(--money-negative) 48%, var(--border))"),
	)
	rule(".txn-edit-delete:focus-visible",
		outline("2px solid var(--money-negative)"),
		outlineOffset("2px"),
	)
	rule(".set-foot > .txn-edit-delete",
		marginRight("auto"),
	)
}
