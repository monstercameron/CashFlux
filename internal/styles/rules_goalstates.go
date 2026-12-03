// SPDX-License-Identifier: MIT

package styles

// registerGoalStatesWidget styles the dashboard "Goals at a glance" tile: a row of
// three count cells (Current / Missed / Completed) rendered as quiet buttons. Each is
// a large serif number over a small uppercase label. Only the Missed cell takes a
// tone (red) and only when it carries a count; Completed reads in the up/green so a
// finished goal feels earned. Theme tokens only, so it tracks light + dark.
func registerGoalStatesWidget() {
	rule(".dash-goalstates",
		display("grid"),
		gridTemplateColumns("repeat(3, 1fr)"),
		gap("var(--space-2)"),
		height("100%"),
		alignItems("stretch"),
	)
	// Each count is a button (opens /goals). Quiet by default — a hairline frame, no
	// fill — so the three read as one calm cluster, not three loud chips.
	rule(".dash-goalstates .dgs-cell",
		display("flex"),
		flexDirection("column"),
		alignItems("center"),
		justifyContent("center"),
		gap("var(--space-1)"),
		padding("var(--space-3) var(--space-2)"),
		border("var(--border-subtle-line)"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--bg-elev) 45%, transparent)"),
		color("var(--text)"),
		font("inherit"),
		cursor("pointer"),
		transition("border-color var(--motion-fast) var(--ease-standard), background var(--motion-fast) var(--ease-standard), transform var(--motion-fast) var(--ease-standard)"),
	)
	rule(".dash-goalstates .dgs-cell:hover",
		borderColor("var(--text-dim)"),
		background("color-mix(in srgb, var(--bg-elev) 75%, transparent)"),
	)
	rule(".dash-goalstates .dgs-cell:active",
		transform("translateY(1px)"),
	)
	rule(".dash-goalstates .dgs-cell:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)
	// The number leads: big, serif, tabular so the three align.
	rule(".dash-goalstates .dgs-n",
		fontSize("var(--font-size-2xl)"),
		lineHeight("1.05"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		color("var(--text)"),
	)
	rule(".dash-goalstates .dgs-k",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.06em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
	)
	// Completed: an earned green on the number.
	rule(".dash-goalstates .dgs-cell.is-done .dgs-n",
		color("var(--up, #4ea777)"),
	)
	// Missed: red tone + a faint red wash, drawn ONLY when the cell carries a count
	// (the widget adds .is-missed only for count > 0), so a clean slate stays calm.
	rule(".dash-goalstates .dgs-cell.is-missed",
		borderColor("color-mix(in srgb, var(--down, #d8716f) 45%, var(--border))"),
		background("color-mix(in srgb, var(--down, #d8716f) 8%, transparent)"),
	)
	rule(".dash-goalstates .dgs-cell.is-missed .dgs-n",
		color("var(--down, #d8716f)"),
	)
}
