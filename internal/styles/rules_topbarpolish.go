// SPDX-License-Identifier: MIT

package styles

// registerTopbarPolish refines the global sticky top bar (.topbar) and its
// popovers (+ Add, Notifications preview, ⋯ More) to match the calm, tokenized
// visual hierarchy of the redesigned CashFlux pages:
//   - Frosted sticky glass surface with subtle hairline bottom separator;
//   - Clean ghost-style utility buttons (sidebar toggle, music, sync, bell,
//     profile, ⋯ More) that stay quiet at rest and lift gently on hover instead
//     of competing as five heavy outlined squares;
//   - Unmistakable primary + Add CTA with soft accent elevation;
//   - Tokenized elevated popovers (.add-menu, .notify-panel) with crisp row
//     spacing, icon alignment, and hairline section dividers.
//
// 100% canonical theme tokens — zero hardcoded hex colors.
func registerTopbarPolish() {
	const (
		hair = "1px solid color-mix(in srgb, var(--border) 68%, transparent)"
	)

	// --- Frosted Sticky Surface -------------------------------------------------
	rule(".topbar",
		background("color-mix(in srgb, var(--bg-base) 86%, transparent)"),
		prop("backdrop-filter", "blur(12px)"),
		prop("-webkit-backdrop-filter", "blur(12px)"),
		borderBottom(hair),
		padding("0.55rem var(--gap-panel)"),
		minHeight("58px"),
		gap("0.65rem"),
	)

	// --- Left Zone: Ghost Menu Toggle + Crisp Title -----------------------------
	rule(".topbar .tb-menu",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		width("34px"),
		height("34px"),
		borderRadius("var(--radius-md)"),
		border("1px solid transparent"),
		background("transparent"),
		color("var(--text-dim)"),
		transition("background 0.14s ease, border-color 0.14s ease, color 0.14s ease"),
	)
	rule(".topbar .tb-menu:hover",
		background("color-mix(in srgb, var(--bg-elev) 85%, transparent)"),
		borderColor("color-mix(in srgb, var(--border) 70%, transparent)"),
		color("var(--text)"),
	)
	rule(".topbar .tb-menu:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)
	rule(".topbar .tb-title h1",
		letterSpacing("-0.015em"),
		lineHeight("1.15"),
		color("var(--text)"),
	)

	// --- Context Zone: Period Stepper & Status Chips ----------------------------
	rule(".topbar .tb-context",
		gap("0.45rem"),
	)
	rule(".topbar .tb-context .period-pill, .topbar .tb-context .reso-control",
		borderRadius("var(--radius-pill)"),
		border(hair),
		background("color-mix(in srgb, var(--bg-elev) 70%, var(--bg-card))"),
	)

	// --- Right Actions Cluster: Quiet Utilities + Dominant + Add CTA ------------
	rule(".topbar .tb-actions",
		display("inline-flex"),
		alignItems("center"),
		gap("0.3rem"),
		marginLeft("auto"),
		paddingLeft("0.55rem"),
		borderLeft("none"),
	)
	// Calm ghost treatment for secondary icon tools so they never compete with + Add.
	rule(".topbar .tb-actions .btn-tool:not(.btn-primary), .topbar .tb-actions .audio-toggle, .topbar .tb-actions .notify-bell, .topbar .tb-actions [data-testid=\"profile-switch-btn\"], .topbar .tb-actions [data-testid=\"topbar-more\"]",
		width("34px"),
		height("34px"),
		minWidth("34px"),
		minHeight("34px"),
		padding("0"),
		borderRadius("var(--radius-md)"),
		border("1px solid transparent"),
		background("transparent"),
		color("var(--text-dim)"),
		boxShadow("none"),
		transition("background 0.14s ease, border-color 0.14s ease, color 0.14s ease"),
	)
	rule(".topbar .tb-actions .btn-tool:not(.btn-primary):hover, .topbar .tb-actions .audio-toggle:hover, .topbar .tb-actions .notify-bell:hover, .topbar .tb-actions [data-testid=\"profile-switch-btn\"]:hover, .topbar .tb-actions [data-testid=\"topbar-more\"]:hover",
		background("color-mix(in srgb, var(--bg-elev) 90%, transparent)"),
		borderColor("color-mix(in srgb, var(--border) 72%, transparent)"),
		color("var(--text)"),
	)
	rule(".topbar .tb-actions .btn-tool:not(.btn-primary)[aria-expanded=\"true\"], .topbar .tb-actions .audio-toggle.is-active, .topbar .tb-actions .btn-tool:not(.btn-primary).is-active",
		background("color-mix(in srgb, var(--accent) 14%, var(--bg-elev))"),
		borderColor("color-mix(in srgb, var(--accent) 42%, transparent)"),
		color("var(--accent)"),
	)
	// Keep the muted audio toggle extra quiet at rest.
	rule(".topbar .tb-actions .audio-toggle.is-disabled",
		opacity("0.68"),
	)
	rule(".topbar .tb-actions .audio-toggle.is-disabled:hover",
		opacity("1"),
	)

	// Primary + Add CTA: unmistakable focal point in the top bar.
	rule(".topbar .tb-actions [data-testid=\"add-menu-btn\"]",
		width("36px"),
		height("34px"),
		minWidth("36px"),
		minHeight("34px"),
		padding("0"),
		borderRadius("var(--radius-md)"),
		border("1px solid color-mix(in srgb, var(--accent) 70%, transparent)"),
		background("var(--accent)"),
		color("var(--accent-fg, var(--bg-base))"),
		boxShadow("0 2px 10px color-mix(in srgb, var(--accent) 28%, transparent)"),
		transition("transform 0.14s ease, box-shadow 0.14s ease, filter 0.14s ease"),
	)
	rule(".topbar .tb-actions [data-testid=\"add-menu-btn\"]:hover",
		filter("brightness(1.06)"),
		boxShadow("0 4px 14px color-mix(in srgb, var(--accent) 36%, transparent)"),
	)
	rule(".topbar .tb-actions [data-testid=\"add-menu-btn\"]:focus-visible, .topbar .tb-actions .btn-tool:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)

	// Notification badge pinned cleanly at top-right of the bell icon.
	rule(".topbar .notify-wrap",
		position("relative"),
		display("inline-flex"),
		alignItems("center"),
	)
	rule(".topbar .notify-badge",
		position("absolute"),
		top("2px"),
		right("2px"),
		minWidth("16px"),
		height("16px"),
		padding("0 4px"),
		borderRadius("var(--radius-pill)"),
		background("var(--danger)"),
		color("var(--bg-base)"),
		fontSize("10px"),
		fontWeight("700"),
		lineHeight("16px"),
		textAlign("center"),
		fontVariantNumeric("tabular-nums"),
		pointerEvents("none"),
	)

	// --- Tokenized Topbar Popovers (+ Add, Notifications, ⋯ More) ---------------
	rule(".topbar .add-menu, .topbar .notify-panel",
		borderRadius("var(--radius-xl)"),
		border("1px solid var(--border)"),
		background("var(--bg-card)"),
		boxShadow("0 12px 32px color-mix(in srgb, var(--bg) 55%, transparent)"),
		padding("0.45rem"),
	)
	rule(".topbar .add-menu .add-item",
		width("100%"),
		padding("0.5rem 0.65rem"),
		borderRadius("var(--radius-md)"),
		fontSize("var(--type-13)"),
		color("var(--text)"),
		transition("background 0.12s ease, color 0.12s ease"),
	)
	rule(".topbar .add-menu .add-item:hover",
		background("color-mix(in srgb, var(--accent) 10%, var(--bg-elev))"),
	)
	rule(".topbar .add-menu .add-menu-section",
		padding("0.45rem 0.65rem 0.2rem"),
		marginTop("0.25rem"),
		borderTop(hair),
		fontSize("var(--type-11)"),
		fontWeight("700"),
		letterSpacing("0.07em"),
		prop("text-transform", "uppercase"),
		color("var(--text-faint)"),
	)
	rule(".topbar .tb-more-quick-wrap",
		padding("0.25rem 0.35rem 0.4rem"),
		marginBottom("0.25rem"),
		borderBottom(hair),
	)
	rule(".topbar .tb-more-quick-label",
		display("block"),
		padding("0 0.3rem 0.25rem"),
		fontSize("var(--type-11)"),
		fontWeight("700"),
		letterSpacing("0.07em"),
		prop("text-transform", "uppercase"),
		color("var(--text-faint)"),
	)
	rule(".topbar .notify-preview-row",
		padding("0.55rem 0.65rem"),
		borderRadius("var(--radius-md)"),
		borderBottom(hair),
	)
	rule(".topbar .notify-preview-row:last-child",
		borderBottom("none"),
	)

	// --- Responsive & Reduced Motion --------------------------------------------
	ruleMedia("(max-width: 640px)", ".topbar",
		padding("0.45rem var(--gap-item)"),
		minHeight("52px"),
	)
	ruleMedia("(max-width: 640px)", ".topbar .tb-actions",
		borderLeft("none"),
		paddingLeft("0"),
		gap("0.2rem"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".topbar .tb-menu, .topbar .tb-actions .btn-tool, .topbar .add-menu .add-item",
		transition("none"),
	)
}
