// SPDX-License-Identifier: MIT

package styles

// registerSavedViews styles the transactions toolbar "Views" popover (TX3): the
// saved-view rows (name + live count/total + actions), the inline save/alert
// forms, the crossed-threshold notice, and the pinned dashboard tile. All colors
// come from theme tokens so the surface tracks light/dark.
func registerSavedViews() {
	rule(".saved-views-menu",
		minWidth("18rem"),
		maxWidth("22rem"),
		padding("var(--space-2)"),
	)
	rule(".saved-views-head",
		padding("var(--space-1) var(--space-2)"),
	)
	rule(".saved-views-save",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		width("100%"),
	)
	rule(".saved-views-save.is-disabled",
		opacity("var(--disabled-opacity)"),
		cursor("not-allowed"),
	)
	// The leading + affordance: keep the icon at a small, fixed scale (the shared
	// btn-tool svg sizing doesn't reach this row, which is why the raw glyph used to
	// render ~100px). Never let it shrink or grow with the row's flex layout.
	rule(".saved-views-save svg",
		width("1rem"),
		height("1rem"),
		flexShrink("0"),
	)
	rule(".saved-views-empty",
		padding("var(--space-2)"),
		fontSize("var(--font-size-md)"),
	)
	rule(".saved-views-list",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		marginTop("var(--space-1)"),
	)
	rule(".saved-view-row",
		borderTop("var(--border-hairline)"),
		padding("var(--space-2) var(--space-1)"),
	)
	rule(".saved-view-main",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".saved-view-apply",
		display("flex"),
		flexDirection("column"),
		alignItems("flex-start"),
		flex("1 1 auto"),
		gap("var(--space-1)"),
		padding("var(--space-1) var(--space-2)"),
		border("none"),
		background("transparent"),
		color("var(--text)"),
		cursor("pointer"),
		borderRadius("var(--radius-md)"),
		textAlign("left"),
	)
	rule(".saved-view-apply:hover",
		background("var(--bg-elev)"),
	)
	rule(".saved-view-name",
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-md)"),
	)
	rule(".saved-view-actions",
		display("flex"),
		gap("var(--space-1)"),
		flexShrink("0"),
	)
	rule(".saved-view-alert",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		marginTop("var(--space-2)"),
		padding("var(--space-2) var(--space-2)"),
		borderRadius("var(--radius-md)"),
		background("var(--accent-dim)"),
		color("var(--text)"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".saved-view-alert-form",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		marginTop("var(--space-2)"),
		padding("var(--space-2)"),
		borderRadius("var(--radius-md)"),
		background("var(--bg-elev)"),
	)
	rule(".saved-views-form",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		padding("var(--space-2)"),
	)
	rule(".saved-views-form-actions",
		display("flex"),
		justifyContent("flex-end"),
		gap("var(--space-2)"),
	)
	// The pinned dashboard tile: one click-through card that reads as a saved view —
	// an eyebrow (filter icon + "Saved view"), the live total as a serif hero figure,
	// the match count, and an accent "Open ›" affordance. Sits inside the standard
	// Widget chrome (which carries the view name as the tile title).
	// The tile fills the resizable widget body (flex:1) and is a size container, so its
	// content responds to whatever dimensions the user drags it to — the figure scales
	// with the tile width and truncates rather than overflowing, and the labels drop
	// out at small sizes (see the @container rules below).
	rule(".saved-view-tile",
		display("flex"),
		flexDirection("column"),
		justifyContent("center"),
		gap("var(--space-2)"),
		width("100%"),
		flex("1"),
		minWidth("0"),
		minHeight("0"),
		padding("var(--space-1)"),
		border("none"),
		background("transparent"),
		color("var(--text)"),
		cursor("pointer"),
		textAlign("left"),
		overflow("hidden"),
		prop("container-type", "inline-size"),
	)
	rule(".saved-view-tile-eyebrow",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		minWidth("0"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.08em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
	)
	rule(".saved-view-tile-eyebrow span",
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".saved-view-tile-ico",
		width("0.85rem"),
		height("0.85rem"),
		color("var(--accent)"),
		flexShrink("0"),
	)
	rule(".saved-view-tile-body",
		display("flex"),
		alignItems("flex-end"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		minWidth("0"),
	)
	rule(".saved-view-tile-figs",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
	)
	rule(".saved-view-tile-total",
		prop("font-family", "var(--font-serif)"),
		// Scale with the tile width so a narrow (1-col) tile shrinks the figure instead
		// of clipping it; clamp keeps it readable and never larger than the 2-col hero.
		fontSize("var(--font-size-hero)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("-0.01em"),
		lineHeight("1.05"),
		prop("font-variant-numeric", "tabular-nums"),
		color("var(--text)"),
		maxWidth("100%"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".saved-view-tile-sub",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		prop("font-variant-numeric", "tabular-nums"),
		maxWidth("100%"),
		overflow("hidden"),
		textOverflow("ellipsis"),
		whiteSpace("nowrap"),
	)
	rule(".saved-view-tile-go",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		flexShrink("0"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--accent)"),
	)
	rule(".saved-view-tile-go-ico",
		width("0.95rem"),
		height("0.95rem"),
	)
	// Hover: nudge the affordance so the whole card reads as tappable.
	rule(".saved-view-tile:hover .saved-view-tile-go",
		textDecoration("underline"),
	)
	// Responsive degradation, keyed off the tile's own width (it is an inline-size
	// container): on a narrow tile drop the eyebrow's "Saved view" text (keep the
	// icon) and the Open label (keep the chevron), so the figure keeps room.
	rawBlock("@container (max-width:210px){.saved-view-tile-eyebrow span{display:none}.saved-view-tile-go span{display:none}}")
}
