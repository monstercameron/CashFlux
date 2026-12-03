// SPDX-License-Identifier: MIT

package styles

// registerNotifyHistorySurface emits the tokenized styles for the Notifications
// history/archive tab and shared .nhx- controls. All colors and motion durations
// reference canonical theme tokens (zero hardcoded hex values).
func registerNotifyHistorySurface() {
	// --- Legacy .nhx-toggle chrome kept for any non-migrated surfaces --------
	rule(".nhx-head",
		display("flex"),
		alignItems("center"),
		justifyContent("flex-start"),
		marginBottom("var(--space-3)"),
	)
	rule(".nhx-toggle",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		padding("var(--space-1)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--bg-elev) 45%, transparent)"),
	)
	rule(".nhx-toggle-btn",
		appearance("none"),
		border("0"),
		background("transparent"),
		color("var(--text)"),
		font("inherit"),
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-medium)"),
		padding("var(--space-2) var(--space-4)"),
		borderRadius("var(--radius-pill)"),
		cursor("pointer"),
		transition("var(--card-transition)"),
	)
	rule(".nhx-toggle-btn:hover",
		background("color-mix(in srgb, var(--bg-elev) 70%, transparent)"),
	)
	rule(".nhx-toggle-btn[aria-selected=\"true\"]",
		background("color-mix(in srgb, var(--accent) 14%, transparent)"),
		color("var(--accent)"),
		fontWeight("var(--font-weight-semibold)"),
	)

	// --- History search + severity filter bar --------------------------------
	rule(".nhx-bar",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-3)"),
	)
	rule(".nhx-search",
		flex("1 1 220px"),
		minWidth("0"),
		appearance("none"),
		padding("var(--space-2) var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius)"),
		background("var(--bg-card)"),
		color("var(--text)"),
		font("inherit"),
		fontSize("var(--font-size-md)"),
		transition("var(--card-transition)"),
	)
	rule(".nhx-search:focus",
		outline("none"),
		borderColor("var(--accent)"),
	)
	rule(".nhx-select",
		appearance("none"),
		padding("var(--space-2) var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius)"),
		background("var(--bg-card)"),
		color("var(--text)"),
		font("inherit"),
		fontSize("var(--font-size-md)"),
		cursor("pointer"),
		transition("var(--card-transition)"),
	)
	rule(".nhx-select:focus",
		outline("none"),
		borderColor("var(--accent)"),
	)

	// --- Archived alert list -------------------------------------------------
	rule(".nhx-list",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		listStyle("none"),
		margin("0"),
		padding("0"),
	)
	rule(".nhx-row",
		display("flex"),
		alignItems("flex-start"),
		gap("var(--space-3)"),
		padding("var(--space-3) var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius)"),
		background("color-mix(in srgb, var(--bg-elev) 36%, var(--bg-card))"),
		transition("var(--card-transition)"),
	)
	rule(".nhx-row:hover",
		borderColor("color-mix(in srgb, var(--accent) 30%, var(--border))"),
		background("color-mix(in srgb, var(--bg-elev) 60%, var(--bg-card))"),
	)
	rule(".nhx-row.is-unread",
		boxShadow("inset 3px 0 0 var(--accent)"),
	)
	rule(".nhx-row.is-read",
		opacity("0.78"),
	)

	// Tokenized severity indicators (never raw hex).
	rule(".nhx-dot",
		flexShrink("0"),
		width("0.65rem"),
		height("0.65rem"),
		marginTop("var(--space-1)"),
		borderRadius("var(--radius-pill)"),
		background("var(--accent)"),
	)
	rule(".nhx-dot.sev-critical",
		background("var(--danger)"),
	)
	rule(".nhx-dot.sev-warning",
		background("var(--warn)"),
	)
	rule(".nhx-dot.sev-info",
		background("color-mix(in srgb, var(--accent) 80%, var(--text))"),
	)

	rule(".nhx-body",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
		flex("1 1 auto"),
	)
	rule(".nhx-msg",
		color("var(--text)"),
		fontSize("var(--font-size-md)"),
		lineHeight("1.35"),
		overflowWrap("anywhere"),
	)
	rule(".nhx-foot",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2) var(--space-2)"),
	)
	rule(".nhx-sev-tag",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.05em"),
		textTransform("uppercase"),
		color("var(--text-dim)"),
	)
	rule(".nhx-sev-tag.sev-critical",
		color("var(--danger)"),
	)
	rule(".nhx-sev-tag.sev-warning",
		color("var(--warn)"),
	)
	rule(".nhx-time",
		fontSize("var(--font-size-xs)"),
		color("var(--text-faint)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".nhx-sep",
		color("var(--text-faint)"),
	)
}
