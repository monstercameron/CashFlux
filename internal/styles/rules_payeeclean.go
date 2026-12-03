// SPDX-License-Identifier: MIT

package styles

// registerPayeeCleanSurface emits the per-transaction payee-cleanup flip modal (SM-1):
// the read-only raw descriptor, the clean-name row (input + AI suggest), the scope
// control, and the footer. Theme tokens only.
func registerPayeeCleanSurface() {
	rule(".pclean",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
		padding("var(--space-5)"),
	)
	// The raw descriptor, shown as a quiet monospace-ish chip so it's clearly "the
	// literal string on the transaction," distinct from the editable clean name.
	rule(".pclean-raw-val",
		marginTop("var(--space-1)"),
		padding("var(--space-2) var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--bg-elev) 45%, transparent)"),
		color("var(--text)"),
		fontFamily("var(--font-mono)"),
		fontSize("var(--font-size-sm)"),
		overflowWrap("anywhere"),
	)
	// The clean-name input fills the row; the AI suggest button trails it.
	rule(".pclean-name-row .field",
		flex("1 1 auto"),
		minWidth("0"),
	)
	rule(".pclean-scope",
		display("flex"),
		flexDirection("column"),
	)
	// Footer sits below a hairline, actions right-aligned.
	rule(".pclean-foot",
		marginTop("var(--space-1)"),
		paddingTop("var(--space-4)"),
		borderTop("1px solid color-mix(in srgb, var(--border) 60%, transparent)"),
	)

	// Rename history: the merchant's clean-name lineage as a compact bordered list —
	// the raw original at the top (monospace/muted, matching the raw chip), any prior
	// names in the middle, and the name in effect at the bottom (accented). Radius
	// matches the .pclean-raw-val chip so the two insets read as one family.
	rule(".pclean-history",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".pclean-history-list",
		display("flex"),
		flexDirection("column"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		overflow("hidden"),
	)
	rule(".pclean-history-item",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		padding("var(--space-2) var(--space-3)"),
		borderTop("1px solid color-mix(in srgb, var(--border) 60%, transparent)"),
		fontSize("var(--font-size-md)"),
	)
	rule(".pclean-history-list .pclean-history-item:first-child",
		borderTop("0"),
	)
	rule(".pclean-history-name",
		minWidth("0"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
		color("var(--text)"),
	)
	rule(".pclean-history-meta",
		flexShrink("0"),
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
		fontVariantNumeric("tabular-nums"),
	)
	// The original raw string reads like the raw chip: monospace + dimmed.
	rule(".pclean-history-item.is-raw .pclean-history-name",
		fontFamily("var(--font-mono)"),
		color("var(--text-dim)"),
	)
	// The name in effect stands out in the accent tone.
	rule(".pclean-history-item.is-current .pclean-history-name",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--accent)"),
	)
	rule(".pclean-history-item.is-current .pclean-history-meta",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--accent)"),
	)
}
