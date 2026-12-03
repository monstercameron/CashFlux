// SPDX-License-Identifier: MIT

package styles

// registerTxnUpcoming emits the ledger's pending-vs-posted strip: this month's
// still-unposted scheduled charges as ghost rows above the transactions table.
// The visual grammar is deliberate — dashed hairline, dimmed ink, an UPCOMING
// badge — so a schedule entry can never be misread as a posted transaction.
// Theme tokens only.
func registerTxnUpcoming() {
	rule(".txn-upcoming",
		display("block"),
		width("100%"),
		textAlign("left"),
		font("inherit"),
		color("inherit"),
		background("none"),
		border("var(--border-dashed)"),
		borderRadius("var(--radius-lg)"),
		padding("var(--space-3) var(--space-4)"),
		marginBottom("var(--space-3)"),
		cursor("pointer"),
	)
	rule(".txn-upcoming:hover, .txn-upcoming:focus-visible",
		borderColor("var(--accent)"),
	)
	rule(".txn-upcoming-head",
		display("flex"),
		alignItems("baseline"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
		marginBottom("var(--space-2)"),
	)
	rule(".txn-upcoming-heading",
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-md)"),
		color("var(--text)"),
	)
	rule(".txn-upcoming-rows",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".txn-upcoming-row",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		opacity("0.72"),
		fontSize("var(--font-size-md)"),
	)
	rule(".txn-upcoming-badge",
		flexShrink("0"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		border("var(--border-dashed)"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.08em"),
		textTransform("uppercase"),
	)
	rule(".txn-upcoming-amt",
		color("var(--text-dim)"),
	)
}
