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
		padding("var(--space-2) var(--gap-panel)"),
		minHeight("58px"),
		gap("var(--space-3)"),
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
		transition("background var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard)"),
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
		gap("var(--space-2)"),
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
		gap("var(--space-1)"),
		marginLeft("auto"),
		paddingLeft("var(--space-2)"),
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
		transition("background var(--motion-fast) var(--ease-standard), border-color var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard)"),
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
		transition("transform var(--motion-fast) var(--ease-standard), box-shadow var(--motion-fast) var(--ease-standard), filter var(--motion-fast) var(--ease-standard)"),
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
		padding("0 var(--space-1)"),
		borderRadius("var(--radius-pill)"),
		background("var(--danger)"),
		color("var(--bg-base)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("16px"),
		textAlign("center"),
		fontVariantNumeric("tabular-nums"),
		pointerEvents("none"),
	)

	// --- Tokenized Topbar Popovers (+ Add, ⋯ More) ------------------------------
	// Notification tray uses the shared .cf-tray component styles from rules_uicomponents.go.
	rule(".topbar .add-menu",
		borderRadius("var(--radius-lg)"),
		border("var(--border-hairline)"),
		background("var(--bg-card)"),
		boxShadow("0 12px 32px color-mix(in srgb, var(--bg) 55%, transparent)"),
		padding("var(--space-2)"),
	)
	rule(".topbar .add-menu .add-item",
		width("100%"),
		padding("var(--space-2) var(--space-3)"),
		borderRadius("var(--radius-md)"),
		fontSize("var(--font-size-sm)"),
		color("var(--text)"),
		transition("background var(--motion-fast) var(--ease-standard), color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".topbar .add-menu .add-item:hover",
		background("color-mix(in srgb, var(--accent) 10%, var(--bg-elev))"),
	)
	rule(".topbar .add-menu .add-menu-section",
		padding("var(--space-2) var(--space-3) var(--space-1)"),
		marginTop("var(--space-1)"),
		borderTop(hair),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.07em"),
		prop("text-transform", "uppercase"),
		color("var(--text-faint)"),
	)
	rule(".topbar .tb-more-quick-wrap",
		padding("var(--space-1) var(--space-2) var(--space-2)"),
		marginBottom("var(--space-1)"),
		borderBottom(hair),
	)
	rule(".topbar .tb-more-quick-label",
		display("block"),
		padding("0 var(--space-1) var(--space-1)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.07em"),
		prop("text-transform", "uppercase"),
		color("var(--text-faint)"),
	)

	// --- Responsive & Reduced Motion --------------------------------------------
	ruleMedia("(max-width: 640px)", ".topbar",
		padding("var(--space-2) var(--gap-item)"),
		minHeight("52px"),
	)
	ruleMedia("(max-width: 640px)", ".topbar .tb-actions",
		borderLeft("none"),
		paddingLeft("0"),
		gap("var(--space-1)"),
	)
	// On a phone the bell sits mid-row, so a tray pinned to the bell's right
	// edge ran off the left of the screen. There the tray hangs from the top bar
	// instead (the bell's wrapper stops being its anchor), spanning the screen
	// with a small inset on each side.
	ruleMedia("(max-width: 640px)", ".topbar .notify-wrap",
		position("static"),
	)
	ruleMedia("(max-width: 640px)", ".topbar .notify-wrap > .cf-tray",
		top("calc(100% + var(--space-1))"),
		left("var(--space-3)"),
		right("var(--space-3)"),
		width("auto"),
	)
	ruleMedia("(prefers-reduced-motion: reduce)", ".topbar .tb-menu, .topbar .tb-actions .btn-tool, .topbar .add-menu .add-item",
		transition("none"),
	)
}
