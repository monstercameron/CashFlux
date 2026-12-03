// SPDX-License-Identifier: MIT

package styles

// registerCatSuggestSurface emits the per-transaction categorize affordance (SM-2):
// the inline row chip that files a charge in one click, and the flip modal opened
// from the row kebab. Theme tokens only.
func registerCatSuggestSurface() {
	// --- the inline row chip ---------------------------------------------------
	// It sits in the category cell of an UNCATEGORIZED row, so it has to read as an
	// offer rather than as a filed category: accent-tinted and outlined, where a
	// real category name in that column is plain text.
	rule(".txn-catsuggest",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		maxWidth("100%"),
		padding("var(--space-1) var(--space-2)"),
		border("1px dashed color-mix(in srgb, var(--accent) 55%, transparent)"),
		borderRadius("var(--radius-sm)"),
		background("color-mix(in srgb, var(--accent) 8%, transparent)"),
		color("var(--accent)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1.35"),
		cursor("pointer"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".txn-catsuggest:hover",
		background("color-mix(in srgb, var(--accent) 16%, transparent)"),
		borderStyle("solid"),
	)
	rule(".txn-catsuggest:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("1px"),
	)

	// --- the flip modal --------------------------------------------------------
	rule(".csug",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
		padding("var(--space-5)"),
	)
	// The charge being filed, as a quiet read-only inset — the same chip family as
	// the payee-cleanup modal's raw descriptor, so the two read as one system.
	rule(".csug-txn-val",
		display("flex"),
		alignItems("baseline"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		marginTop("var(--space-1)"),
		padding("var(--space-2) var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--bg-elev) 45%, transparent)"),
	)
	rule(".csug-txn-payee",
		minWidth("0"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
		color("var(--text)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".csug-txn-amt",
		flexShrink("0"),
		color("var(--text)"),
		fontVariantNumeric("tabular-nums"),
	)
	// The suggestion + its evidence. The accent tint marks it as a proposal; the
	// "why" line under it is what makes it judgeable rather than merely trusted.
	rule(".csug-suggest",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		padding("var(--space-3) var(--space-3)"),
		border("1px solid color-mix(in srgb, var(--accent) 35%, var(--border))"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--accent) 6%, transparent)"),
	)
	rule(".csug-suggest-name",
		color("var(--accent)"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-lg)"),
	)
	rule(".csug-why",
		margin("0"),
	)
	rule(".csug-none",
		margin("0"),
		padding("var(--space-3) var(--space-3)"),
		border("var(--border-dashed)"),
		borderRadius("var(--radius-lg)"),
	)
	// The picker fills the row; the Smart+ ask trails it, mirroring the payee
	// modal's name row so the two AI affordances sit in the same place.
	rule(".csug-pick-row .field",
		flex("1 1 auto"),
		minWidth("0"),
	)
	rule(".csug-ainote",
		margin("0"),
	)
	rule(".csug-batch",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		paddingTop("var(--space-1)"),
	)
}
