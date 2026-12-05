// SPDX-License-Identifier: MIT

package styles

// registerBV7G styles the budget dialogs with the shared page type scale and
// gives the month review's leftover summary a readable, aligned layout.
func registerBV7G() {
	rule(".acct-edit-form.cover-all, .mc-body",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-regular)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".cover-all .cover-all-row-name, .mc-section-title",
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".cover-all .cover-all-row-over, .mc-body .budget-sub, .mc-leftover-head, .mc-leftover-outcome",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-regular)"),
	)
	rule(".mc-leftovers",
		display("grid"),
		gap("var(--space-2)"),
	)
	rule(".mc-leftover-head, .mc-leftover-row",
		display("grid"),
		gridTemplateColumns("minmax(7rem, 1.3fr) minmax(4.5rem, 0.7fr) minmax(5rem, 0.75fr) minmax(4.5rem, 0.7fr) minmax(5.5rem, 0.8fr) minmax(7rem, 1fr)"),
		prop("column-gap", "var(--space-2)"),
		alignItems("center"),
	)
	rule(".mc-leftover-head",
		color("var(--muted)"),
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".mc-leftover-row",
		padding("var(--space-2) 0"),
		borderBottom("1px solid color-mix(in srgb, var(--border) 55%, transparent)"),
	)
	rule(".mc-leftover-amount, .mc-leftover-monthly",
		fontVariantNumeric("tabular-nums"),
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".budget-edit .budget-edit-row",
		gridTemplateColumns("repeat(2, minmax(0, 1fr))"),
		prop("column-gap", "var(--space-4)"),
		rowGap("var(--space-3)"),
		alignItems("start"),
	)
	rule(".budget-edit [data-testid='budget-edit-method-hint']",
		display("block"),
		lineHeight("1.4"),
		whiteSpace("normal"),
	)
}
