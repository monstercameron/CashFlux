// SPDX-License-Identifier: MIT

package styles

// registerImportPolish emits the refined, token-only visual polish for the
// Import flow and Smart+ PDF statement reader. Zero hardcoded hex colors —
// every surface, border, and tier accent derives from canonical CSS variables.
func registerImportPolish() {
	const (
		gapPanel = "var(--gap-panel, 16px)"
		gapItem  = "var(--gap-item, 10px)"
		hair     = "1px solid var(--border)"
	)

	// Collapse empty hidden form and empty status regions so flex gaps never
	// create dead vertical whitespace above "← All import types".
	rule(".import-panel-hidden-form",
		display("none"),
	)
	rule(".import-status-bar",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".import-status-bar:empty",
		display("none"),
	)

	// --- Stepper (Source → Read → Review) ---------------------------------------
	rule(".import-stepper",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		margin("0"),
		padding("var(--space-1) 0"),
		fontSize("var(--font-size-sm)"),
		color("var(--text-dim)"),
	)
	rule(".import-step",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text-dim)"),
		transition("color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".import-step-dot",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		width("1.25rem"),
		height("1.25rem"),
		borderRadius("var(--radius-pill)"),
		border(hair),
		background("var(--bg)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		color("var(--text-dim)"),
	)
	rule(".import-step.is-active",
		color("var(--text)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".import-step.is-active .import-step-dot",
		borderColor("var(--accent)"),
		background("var(--accent)"),
		color("var(--bg)"),
	)
	rule(".import-step.is-done",
		color("var(--text)"),
	)
	rule(".import-step.is-done .import-step-dot",
		borderColor("color-mix(in srgb, var(--accent) 45%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 14%, transparent)"),
		color("var(--accent)"),
	)
	rule(".import-step-sep",
		width("1.25rem"),
		height("1px"),
		background("var(--border)"),
		flex("0 0 auto"),
	)

	// --- Source Form Header & Tier Identity -------------------------------------
	rule(".import-form-header",
		display("flex"),
		alignItems("flex-start"),
		gap("var(--space-4)"),
		minWidth("0"),
	)
	rule(".import-form-header .tier-icon",
		width("2.35rem"),
		height("2.35rem"),
		borderRadius("var(--radius-lg)"),
	)
	rule(".import-form-header-text",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
		flex("1 1 auto"),
	)
	rule(".import-form-header-row",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
	)
	rule(".import-form-heading",
		margin("0"),
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("-0.01em"),
		color("var(--text)"),
	)

	// --- Smart+ PDF Dropzone & Attached File State ------------------------------
	rule(".pdf-dropzone",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap(gapPanel),
		padding("var(--space-5) var(--space-5)"),
		border("1.5px dashed color-mix(in srgb, var(--border) 90%, var(--text-dim))"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--bg) 72%, var(--bg-elev))"),
		minWidth("0"),
		transition("border-color var(--motion-fast) var(--ease-standard), background-color var(--motion-fast) var(--ease-standard), box-shadow var(--motion-fast) var(--ease-standard)"),
	)
	rule(".pdf-dropzone:hover",
		borderColor("var(--tier-smartplus-border)"),
		background("color-mix(in srgb, var(--tier-smartplus) 4%, var(--bg))"),
	)
	rule(".pdf-dropzone.is-dragover",
		borderStyle("solid"),
		borderColor("var(--tier-smartplus)"),
		background("var(--tier-smartplus-soft)"),
		boxShadow("0 0 0 3px color-mix(in srgb, var(--tier-smartplus) 18%, transparent)"),
	)
	rule(".pdf-dropzone.has-file",
		borderStyle("solid"),
		borderWidth("1px"),
		borderColor("var(--tier-smartplus-border)"),
		background("color-mix(in srgb, var(--tier-smartplus) 6%, var(--bg))"),
	)
	rule(".pdf-dropzone-lead",
		display("flex"),
		alignItems("center"),
		gap("var(--space-4)"),
		minWidth("0"),
		flex("1 1 220px"),
	)
	rule(".pdf-file-badge",
		flex("0 0 auto"),
		width("2.5rem"),
		height("2.5rem"),
		borderRadius("var(--radius-lg)"),
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		border("var(--border-hairline)"),
		background("var(--bg-elev)"),
		color("var(--text-dim)"),
	)
	rule(".pdf-dropzone.has-file .pdf-file-badge",
		borderColor("var(--tier-smartplus-border)"),
		background("var(--tier-smartplus-soft)"),
		color("var(--tier-smartplus)"),
	)
	rule(".pdf-file-meta",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
	)
	rule(".pdf-file-name",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		lineHeight("1.35"),
		prop("overflow-wrap", "anywhere"),
	)
	rule(".pdf-file-sub",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		lineHeight("1.4"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".pdf-dropzone-actions",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		flex("0 0 auto"),
	)
	rule(".pdf-choose-btn",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		gap("var(--space-2)"),
		whiteSpace("nowrap"),
	)

	// --- Pre-run Save Copy Option Row -------------------------------------------
	rule(".pdf-savedoc-card",
		display("flex"),
		alignItems("flex-start"),
		gap("var(--space-3)"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border(hair),
		background("color-mix(in srgb, var(--bg) 55%, var(--bg-elev))"),
		cursor("pointer"),
		transition("border-color var(--motion-fast) var(--ease-standard), background-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".pdf-savedoc-card:hover",
		borderColor("color-mix(in srgb, var(--accent) 35%, var(--border))"),
	)
	rule(".pdf-savedoc-card .cf-check",
		marginTop("var(--space-1)"),
		flex("0 0 auto"),
	)
	rule(".pdf-savedoc-copy",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
	)
	rule(".pdf-savedoc-title",
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text)"),
		lineHeight("1.35"),
	)
	rule(".pdf-savedoc-hint",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		lineHeight("1.4"),
	)

	// --- Inline API Key Readiness Banner ----------------------------------------
	rule(".pdf-key-banner",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap(gapItem),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("1px solid color-mix(in srgb, var(--warn) 34%, var(--border))"),
		background("color-mix(in srgb, var(--warn) 9%, var(--bg))"),
	)
	rule(".pdf-key-banner-copy",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		minWidth("0"),
		flex("1 1 240px"),
		fontSize("var(--font-size-sm)"),
		lineHeight("1.45"),
		color("var(--text)"),
	)
	rule(".pdf-key-banner-icon",
		flex("0 0 auto"),
		color("var(--warn)"),
	)

	// --- Back Navigation Button -------------------------------------------------
	rule(".import-back-btn",
		prop("align-self", "flex-start"),
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		border(hair),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--bg-elev) 70%, transparent)"),
		color("var(--text)"),
		fontSize("var(--font-size-sm)"),
		fontWeight("var(--font-weight-medium)"),
		padding("var(--space-2) var(--space-3)"),
		transition("border-color var(--motion-fast) var(--ease-standard), background-color var(--motion-fast) var(--ease-standard)"),
	)
	rule(".import-back-btn:hover",
		borderColor("color-mix(in srgb, var(--accent) 45%, var(--border))"),
		background("var(--bg-elev)"),
	)

	// --- Primary Read Statement CTA & Accessible Spinner ------------------------
	rule(".pdf-action-bar",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		flexWrap("wrap"),
		gap("var(--space-3)"),
		paddingTop("var(--space-1)"),
	)
	rule(".pdf-action-bar-right",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("var(--space-3)"),
		marginLeft("auto"),
	)
	rule(".pdf-back-btn",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		color("var(--text-dim)"),
	)
	rule(".pdf-back-btn:hover",
		color("var(--text)"),
	)
	rule(".pdf-run-btn",
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		gap("var(--space-2)"),
	)
	rule(".pdf-run-btn.is-processing",
		opacity("1"),
		cursor("progress"),
	)
	rule(".pdf-run-btn .key-gate-mark",
		marginLeft("var(--space-1)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, currentColor 16%, transparent)"),
		color("currentColor"),
		opacity("0.92"),
	)
	rule(".pdf-run-spinner",
		borderColor("color-mix(in srgb, currentColor 32%, transparent)"),
		borderTopColor("currentColor"),
	)

	// --- Calm Privacy Disclosure Footer -----------------------------------------
	rule(".import-disclosure-box",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		paddingTop("var(--space-4)"),
		borderTop(hair),
		fontSize("var(--font-size-sm)"),
		lineHeight("1.5"),
		color("var(--text-dim)"),
	)
	rule(".import-disclosure-lead",
		margin("0"),
	)
	rule(".import-disclosure-details summary",
		cursor("pointer"),
		color("var(--text)"),
		fontWeight("var(--font-weight-medium)"),
		fontSize("var(--font-size-sm)"),
		prop("user-select", "none"),
	)
	rule(".import-disclosure-details p",
		margin("var(--space-2) 0 0"),
		fontSize("var(--font-size-xs)"),
		lineHeight("1.5"),
		color("var(--text-dim)"),
		maxWidth("68ch"),
	)
}
