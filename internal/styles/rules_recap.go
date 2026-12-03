// SPDX-License-Identifier: MIT

package styles

// registerRecapSurface emits the Monthly Recap dashboard banner (CG-S1): a
// distinct accent-barred "month in review" — a period heading, then a row of
// stat cells (spend change, top category, biggest expense, biggest change,
// no-spend days), each with a leading glyph and consistent up/down tone. Theme
// tokens only, so it tracks light/dark.
func registerRecapSurface() {
	// A faint accent tint + left bar sets the banner apart from the neutral tiles
	// around it (and from the "Needs attention" card above), so it reads as its
	// own "here's your month" feature rather than more rows.
	rule(".cf-recap",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
		padding("var(--space-4) var(--space-4)"),
		borderLeft("3px solid var(--accent)"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--accent) 5%, transparent)"),
	)

	rule(".cf-recap-head",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		color("var(--text-dim)"),
	)
	rule(".cf-recap-title",
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)

	rule(".cf-recap-stats",
		display("flex"),
		flexWrap("wrap"),
		alignItems("flex-start"),
		gap("var(--space-5)"),
	)
	rule(".cf-recap-stat",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
		flex("1 1 8rem"),
	)
	rule(".cf-recap-stat + .cf-recap-stat",
		borderLeft("1px solid color-mix(in srgb, var(--border) 70%, transparent)"),
		paddingLeft("var(--space-5)"),
	)
	// Label row: a small glyph + the uppercase caption.
	rule(".cf-recap-lbl",
		display("flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.04em"),
		textTransform("uppercase"),
		color("var(--text-dim)"),
	)
	rule(".cf-recap-val",
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1.15"),
		color("var(--text)"),
		fontVariantNumeric("tabular-nums"),
		// Long labels ("Car payment (Marcus)") wrap to two lines instead of clipping to
		// "Car payment (…" — auto-fit up to two lines, then ellipsize (task #6a). Short
		// numeric figures ("↓46%", "$620.00") stay on one line and are unaffected.
		prop("display", "-webkit-box"),
		prop("-webkit-box-orient", "vertical"),
		prop("-webkit-line-clamp", "2"),
		prop("line-clamp", "2"),
		whiteSpace("normal"),
		overflowWrap("anywhere"),
		overflow("hidden"),
		textOverflow("ellipsis"),
	)
	rule(".cf-recap-val.good", color("var(--accent)"))
	rule(".cf-recap-val.bad", color("var(--danger)"))
	rule(".cf-recap-sub",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
}
