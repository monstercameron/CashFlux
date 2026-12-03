// SPDX-License-Identifier: MIT

//go:build js && wasm

package styles

// registerHealthAnalysis emits the /health analysis-surface rules added in the
// redesign: the interactive stress-test blocks, the money-leaks read (recurring
// load + spending creep), and the active-chip state shared with the debt chips.
// Registered from install.go's Register().
func registerHealthAnalysis() {
	// Active state for the shared pill chips (base .chip-btn lives in rules_debt.go).
	rule(".chip-btn.is-active",
		borderColor("color-mix(in srgb, var(--accent) 70%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 16%, var(--bg-elev))"),
		color("var(--text)"),
	)

	// --- Stress-test tile ---
	rule(".hlt-stress-lead",
		fontSize("var(--font-size-lg)"),
		lineHeight("1.5"),
		prop("margin", "0.25rem 0 0.75rem"),
	)
	rule(".hlt-stress-lead b, .hlt-stress-out b",
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".hlt-stress-row",
		display("flex"),
		flexDirection("column"),
		gap("0.4rem"),
		padding("0.7rem 0"),
		prop("border-top", "1px solid var(--border)"),
	)
	rule(".hlt-stress-ctrl",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("0.6rem"),
	)
	rule(".hlt-stress-label",
		fontSize("var(--font-size-xs)"),
		prop("text-transform", "uppercase"),
		letterSpacing("0.06em"),
		minWidth("6.5rem"),
	)
	rule(".hlt-stress-chips",
		display("flex"),
		flexWrap("wrap"),
		gap("0.4rem"),
	)
	rule(".hlt-stress-out",
		prop("margin", "0"),
		fontSize("var(--font-size-lg)"),
		lineHeight("1.5"),
		color("var(--text-dim)"),
	)

	// --- Hero "why this score" contribution breakdown ---
	rule(".hlt-contrib",
		display("flex"),
		flexDirection("column"),
		gap("0.4rem"),
		prop("margin-top", "0.75rem"),
	)
	rule(".hlt-contrib-bar",
		display("flex"),
		width("100%"),
		height("0.7rem"),
		borderRadius("999px"),
		overflow("hidden"),
		background("color-mix(in srgb, var(--bg-elev) 60%, transparent)"),
		border("1px solid var(--border)"),
	)
	rule(".hlt-contrib-seg",
		height("100%"),
	)
	rule(".hlt-contrib-seg + .hlt-contrib-seg",
		prop("border-left", "1px solid color-mix(in srgb, var(--bg) 40%, transparent)"),
	)
	rule(".hlt-contrib-seg.is-good, .hlt-contrib-dot.is-good",
		background("var(--accent)"),
	)
	rule(".hlt-contrib-seg.is-warn, .hlt-contrib-dot.is-warn",
		background("#f59e0b"),
	)
	rule(".hlt-contrib-seg.is-bad, .hlt-contrib-dot.is-bad",
		background("var(--danger)"),
	)
	rule(".hlt-contrib-legend",
		display("flex"),
		flexWrap("wrap"),
		gap("0.35rem 0.9rem"),
	)
	rule(".hlt-contrib-key",
		display("inline-flex"),
		alignItems("center"),
		gap("0.3rem"),
		fontSize("var(--font-size-xs)"),
	)
	rule(".hlt-contrib-dot",
		width("0.55rem"),
		height("0.55rem"),
		borderRadius("50%"),
		prop("flex", "0 0 auto"),
	)
	rule(".hlt-contrib-name",
		color("var(--text-dim)"),
	)
	rule(".hlt-contrib-pts",
		fontVariantNumeric("tabular-nums"),
	)

	// --- Money-leaks tile ---
	rule(".hlt-leak-block",
		display("flex"),
		flexDirection("column"),
		gap("0.35rem"),
	)
	rule(".hlt-leak-head",
		display("flex"),
		alignItems("baseline"),
		flexWrap("wrap"),
		gap("0.5rem"),
	)
	rule(".hlt-leak-figure",
		fontSize("var(--font-size-2xl)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		color("var(--text)"),
	)
	rule(".hlt-creep-row",
		display("flex"),
		alignItems("center"),
		flexWrap("wrap"),
		gap("0.5rem"),
		padding("0.5rem 0.4rem"),
		prop("border-top", "1px solid var(--border)"),
		background("transparent"),
		borderRadius("8px"),
		cursor("pointer"),
	)
	// The chevron drifts right on hover to signal the row drills in.
	rule(".hlt-creep-chev",
		prop("margin-left", "0.2rem"),
		transition("transform 0.16s ease"),
	)
	rule(".hlt-creep-row:hover .hlt-creep-chev, .hlt-step-row:hover svg",
		transform("translateX(2px)"),
	)
	rule(".hlt-creep-name",
		color("var(--text)"),
	)
	rule(".hlt-creep-save",
		fontVariantNumeric("tabular-nums"),
		fontWeight("var(--font-weight-semibold)"),
		prop("margin-left", "auto"),
	)
}
