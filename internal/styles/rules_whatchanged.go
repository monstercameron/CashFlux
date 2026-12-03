// SPDX-License-Identifier: MIT

package styles

// registerWhatChanged styles the dashboard "What changed since your last visit"
// card (E-DB): a calm band in the catch-up/resume family — same card chrome —
// whose rows each read finding → amount → why → evidence, top to bottom, so the
// whole card scans in a few seconds.
func registerWhatChanged() {
	rule(".wc-card",
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-card)"),
		padding("var(--space-3) var(--space-4)"),
		margin("var(--space-3) 0"),
	)
	rule(".wc-head",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		marginBottom("var(--space-2)"),
		fontSize("var(--font-size-md)"),
	)
	rule(".wc-since",
		color("var(--muted)"),
		fontSize("var(--font-size-sm)"),
		flex("1 1 auto"),
	)
	rule(".wc-rows",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".wc-row",
		display("flex"),
		alignItems("flex-start"),
		gap("var(--space-3)"),
	)
	rule(".wc-icon",
		fontSize("var(--font-size-lg)"),
		lineHeight("1.5"),
		flex("0 0 auto"),
	)
	rule(".wc-row-body",
		flex("1 1 auto"),
		minWidth("0"),
	)
	rule(".wc-lead",
		fontSize("var(--font-size-md)"),
	)
	rule(".wc-amt",
		marginLeft("var(--space-2)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".wc-why",
		color("var(--muted)"),
		fontSize("var(--font-size-sm)"),
		marginTop("var(--space-1)"),
	)
	rule(".wc-ev",
		color("var(--text-faint)"),
		fontSize("var(--font-size-xs)"),
		marginTop("var(--space-1)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".wc-row .btn",
		flex("0 0 auto"),
	)
}
