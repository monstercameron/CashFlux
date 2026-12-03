// SPDX-License-Identifier: MIT

package styles

// registerAcctxn emits the ledger status legend and the tighter "Upcoming"
// strip. Theme tokens only (works in light + dark); appended last in Register()
// so its equal-specificity overrides win over the earlier ledger rules.
func registerAcctxn() {
	// --- Row status-glyph legend --------------------------------------------------
	// A single quiet line keying the ✓✓ / ✓ / • markers a row wears, so the status is
	// decoded in words rather than shape+color alone.
	rule(".txn-legend",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-1) var(--space-4)"),
		padding("var(--space-2) var(--space-1) var(--space-1)"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".txn-legend-label",
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.03em"),
		textTransform("uppercase"),
		fontSize("var(--font-size-xs)"),
	)
	rule(".txn-legend-item",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		cursor("help"),
	)
	rule(".txn-legend-glyph",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		fontVariantNumeric("tabular-nums"),
		minWidth("1.1rem"),
		textAlign("center"),
	)

	// --- Compressed "Upcoming" strip ----------------------------------------------
	// Trim the vertical padding so the pending-charges preview reads as a thin band
	// above the ledger instead of a tall block pushing the first real row down.
	rule(".txn-upcoming",
		padding("var(--space-2) var(--space-3)"),
	)
	rule(".txn-upcoming-row",
		padding("var(--space-1) 0"),
	)
}
