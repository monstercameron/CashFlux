// SPDX-License-Identifier: MIT

package styles

// registerNotifySurface styles the redesigned Notifications hub using only
// canonical theme and motion tokens (zero hardcoded hex colors). Registered
// after registerGenerated() so these rules refine legacy .notif* selectors.
func registerNotifySurface() {
	// --- Hub header: sliding TabStrip + concise one-line job caption ----------
	rule(".notif-hub-header",
		display("flex"),
		flexDirection("column"),
		gap("0.55rem"),
		marginBottom("var(--gap-panel)"),
	)
	rule(".nhx-surface > .cf-tab-panel",
		display("flex"),
		flexDirection("column"),
		gap("var(--gap-panel)"),
	)
	rule(".nhx-surface .card",
		marginBottom("0"),
	)
	rule(".notif-tab-job",
		margin("0"),
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
		lineHeight("1.45"),
	)

	// --- Hero secondary bulk-action row + separated filter toolbar -----------
	rule(".notif-hero-bar",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap("0.55rem"),
		marginTop("0.85rem"),
		paddingTop("0.75rem"),
		borderTop("1px solid color-mix(in srgb, var(--border) 70%, transparent)"),
	)
	rule(".notif-hero-safe",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("0.45rem"),
	)
	rule(".notif-toolbar .control-strip",
		margin("0"),
	)

	// --- Tighter, calmer alert row rhythm ------------------------------------
	rule(".notif",
		display("flex"),
		alignItems("flex-start"),
		justifyContent("space-between"),
		gap("0.75rem"),
		padding("0.65rem 0.85rem"),
		borderRadius("var(--radius)"),
		border("1px solid var(--border)"),
		background("color-mix(in srgb, var(--bg-elev) 36%, var(--bg-card))"),
		transition("var(--card-transition)"),
	)
	rule(".notif:hover",
		borderColor("color-mix(in srgb, var(--accent) 30%, var(--border))"),
		background("color-mix(in srgb, var(--bg-elev) 60%, var(--bg-card))"),
	)
	rule(".notif-content-col",
		display("flex"),
		flexDirection("column"),
		gap("0.2rem"),
		flex("1 1 auto"),
		minWidth("0"),
	)
	rule(".notif-body",
		gap("0.18rem"),
	)
	rule(".notif-badge",
		width("30px"),
		height("30px"),
		flexShrink("0"),
	)
	rule(".notif-list",
		display("flex"),
		flexDirection("column"),
		gap("var(--gap-item)"),
	)
	rule(".notif-actions",
		flexShrink("0"),
		alignSelf("center"),
	)

	// Row actions stay quiet at rest and lift to full contrast on hover/focus.
	rule(".notif-icon-btn",
		borderColor("transparent"),
		color("var(--text-faint)"),
		opacity("0.72"),
		transition("var(--card-transition)"),
	)
	rule(".notif:hover .notif-icon-btn, .notif-icon-btn:focus-visible",
		borderColor("var(--border)"),
		color("var(--text)"),
		opacity("1"),
	)
	ruleMedia("(hover: none)", ".notif-icon-btn",
		borderColor("var(--border)"),
		color("var(--text)"),
		opacity("1"),
	)

	// --- Filter chips (100% theme tokens, zero hardcoded hex) ----------------
	rule(".notif-summary-filters",
		display("flex"),
		alignItems("center"),
		gap("0.4rem"),
		flexWrap("wrap"),
	)
	rule(".notif-sev-chip",
		appearance("none"),
		fontFamily("inherit"),
		cursor("pointer"),
		display("inline-flex"),
		alignItems("center"),
		gap("0.35rem"),
		padding("0.3rem 0.65rem"),
		borderRadius("var(--radius-pill)"),
		background("var(--bg-card)"),
		border("1px solid var(--border)"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		transition("var(--card-transition)"),
	)
	rule(".notif-sev-chip:hover",
		borderColor("var(--text-dim)"),
		color("var(--text)"),
	)
	rule(".notif-sev-chip:focus-visible",
		outline("2px solid var(--accent)"),
		outlineOffset("2px"),
	)
	rule(".notif-sev-chip.is-active",
		color("var(--text)"),
		borderColor("color-mix(in srgb, var(--accent) 55%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 14%, transparent)"),
	)
	rule(".notif-sev-chip.sev-critical.is-active",
		borderColor("color-mix(in srgb, var(--danger) 55%, var(--border))"),
		background("color-mix(in srgb, var(--danger) 15%, transparent)"),
	)
	rule(".notif-sev-chip.sev-warning.is-active",
		borderColor("color-mix(in srgb, var(--warn) 55%, var(--border))"),
		background("color-mix(in srgb, var(--warn) 15%, transparent)"),
	)
	rule(".notif-sev-chip.sev-critical .notif-sev-dot",
		background("var(--danger)"),
	)
	rule(".notif-sev-chip.sev-warning .notif-sev-dot",
		background("var(--warn)"),
	)
	rule(".notif-sev-chip.sev-info .notif-sev-dot",
		background("var(--accent)"),
	)
	rule(".notif-sev-chip.all .notif-sev-name",
		color("var(--text)"),
		fontWeight("var(--font-weight-semibold)"),
	)

	// --- Collapsed alert groups (aligned with .cf-disclosure-card) -----------
	rule(".notif-group",
		display("flex"),
		alignItems("center"),
		gap("0.5rem"),
		flexWrap("wrap"),
		padding("0.65rem 0.85rem"),
		borderRadius("var(--radius)"),
		border("1px solid var(--border)"),
		background("color-mix(in srgb, var(--bg-elev) 36%, var(--bg-card))"),
		transition("var(--card-transition)"),
	)
	rule(".notif-group:hover",
		borderColor("color-mix(in srgb, var(--accent) 30%, var(--border))"),
	)
	rule(".notif-group.sev-warning",
		borderColor("color-mix(in srgb, var(--warn) 42%, var(--border))"),
	)
	rule(".notif-group.sev-info",
		borderColor("var(--border)"),
	)
	rule(".notif-group-head",
		display("flex"),
		alignItems("center"),
		gap("0.5rem"),
		width("100%"),
	)
	rule(".notif-group-toggle",
		appearance("none"),
		fontFamily("inherit"),
		cursor("pointer"),
		display("flex"),
		alignItems("center"),
		gap("0.6rem"),
		flex("1 1 auto"),
		minWidth("0"),
		padding("0"),
		border("none"),
		background("transparent"),
		color("var(--text)"),
		textAlign("left"),
	)
	rule(".notif-group-body-text",
		display("flex"),
		flexDirection("column"),
		gap("0.1rem"),
		minWidth("0"),
	)
	rule(".notif-group-title-row",
		display("flex"),
		alignItems("center"),
		gap("0.45rem"),
		flexWrap("wrap"),
	)
	rule(".notif-group-summary",
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-md)"),
		color("var(--text)"),
	)
	rule(".notif-group-hint",
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
	)
	rule(".notif-group-disc",
		display("inline-flex"),
		alignItems("center"),
		gap("0.25rem"),
		marginLeft("auto"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text-dim)"),
		whiteSpace("nowrap"),
	)
	rule(".notif-group-disc svg",
		transition("transform var(--reveal-duration) var(--reveal-ease)"),
	)
	rule(".notif-group.is-open .notif-group-disc svg",
		transform("rotate(180deg)"),
	)
	rule(".notif-group-list",
		display("flex"),
		flexDirection("column"),
		gap("0.45rem"),
		width("100%"),
		marginTop("0.55rem"),
		paddingTop("0.55rem"),
		borderTop("1px solid color-mix(in srgb, var(--border) 75%, transparent)"),
	)

	// --- Mobile actions (#75) ------------------------------------------------
	rule(".notif-actions-m",
		display("none"),
	)
	rule(".notif-m-primary",
		appearance("none"),
		fontFamily("inherit"),
		cursor("pointer"),
		display("inline-flex"),
		alignItems("center"),
		gap("0.3rem"),
		padding("0.3rem 0.6rem"),
		borderRadius("var(--radius-pill)"),
		border("1px solid var(--border)"),
		background("transparent"),
		color("var(--text)"),
		fontSize("var(--font-size-xs)"),
		whiteSpace("nowrap"),
	)
	ruleMedia("(max-width: 640px)", ".notif .notif-actions",
		display("none"),
	)
	ruleMedia("(max-width: 640px)", ".notif-actions-m",
		display("flex"),
		alignItems("center"),
		gap("0.35rem"),
		prop("flex-shrink", "0"),
	)
	ruleMedia("(max-width: 640px)", ".notif-title",
		display("-webkit-box"),
		prop("-webkit-line-clamp", "2"),
		prop("line-clamp", "2"),
		prop("-webkit-box-orient", "vertical"),
		prop("overflow", "hidden"),
		prop("overflow-wrap", "normal"),
		prop("word-break", "normal"),
	)
}
