// SPDX-License-Identifier: MIT

package styles

// registerBudgetTargets emits the styles for per-budget funding targets (BG1) and
// the quick-fill chip strip (BG4) in the budget edit form. The chips read as quiet,
// tappable pills that name a figure and show its value, so picking one is informed.
// Kept in its own file (registered after the generated sheet) so it never touches
// the shared budgets surface rules.
func registerBudgetTargets() {
	// The funding-target editor block sits calmly under the amount/period row.
	rule(".budget-target-section",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		marginTop("var(--space-2)"),
	)

	// Quick-fill: a labelled row above the chip strip.
	rule(".budget-fill-row",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		marginTop("var(--space-1)"),
	)
	rule(".budget-fill-chips",
		display("flex"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
	)
	// Each chip: a bordered pill, accent-tinted on hover, showing "Label · $value".
	rule(".budget-fill-chip",
		display("inline-flex"),
		alignItems("baseline"),
		gap("var(--space-1)"),
		padding("var(--space-1) var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-pill)"),
		background("var(--bg-card)"),
		color("var(--text)"),
		cursor("pointer"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".budget-fill-chip:hover",
		borderColor("var(--accent)"),
		background("var(--hover)"),
	)
	rule(".budget-fill-chip-label",
		fontWeight("var(--font-weight-semibold)"),
	)
}
