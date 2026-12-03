// SPDX-License-Identifier: MIT

//go:build js && wasm

package styles

// registerDebtCoachSurface emits the /debt coaching-surface rules added in the
// interactive redesign: the Watch-outs alert cards, the strategy tuner (segmented
// method picker + extra-payment stepper + live readout), and the teaching
// accordion. It reuses the page's existing visual grammar — the colored left rail
// that says "how hot", the serif display numerals, the config-driven band colors —
// so the new tiles read as one system with the ladder and summary above them.
//
// Chained from install.go's Register(). The band colors (danger / #f59e0b amber /
// accent) match the debt-card rails in rules_gen.go on purpose.
func registerDebtCoachSurface() {
	// Jump-nav targets must land BELOW the fixed header AND the sticky plan bar, not
	// behind them. An ID-list rule in rules_gen.go set only 1.25rem (pre-plan-bar, and
	// missing the new sections); this equal-specificity ID rule is emitted later (this
	// surface registers last), so it wins and covers every section with the measured
	// header height plus the plan bar's height and gaps.
	rule("#sec-overview, #sec-watchouts, #sec-ladder, #sec-tuner, #sec-strategy, #sec-credit, #sec-loans, #sec-calculator, #sec-learn",
		prop("scroll-margin-top", "calc(var(--debt-header, 101px) + 4.5rem)"),
	)

	// Sticky plan-summary bar — pinned below the header so the active plan stays in
	// view down the long page. Solid background so scrolled tiles never show through;
	// z-index below the app topbar (which is 5). grid-column spans the whole bento.
	rule(".debt-planbar",
		position("sticky"),
		// Sit flush below the measured sticky header (published by the tile) plus a
		// small gap; fall back to a sane desktop value before the measure lands.
		prop("top", "calc(var(--debt-header, 101px) + 0.4rem)"),
		zIndex("4"),
		prop("grid-column", "1 / -1"),
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-5)"),
		padding("var(--space-3) var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-card)"),
		boxShadow("0 6px 18px -8px rgba(0,0,0,0.45)"),
	)
	rule(".debt-planbar-item",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
	)
	rule(".debt-planbar-label",
		fontSize("var(--font-size-xs)"),
		prop("text-transform", "uppercase"),
		letterSpacing("0.06em"),
	)
	rule(".debt-planbar-value",
		fontSize("var(--font-size-lg)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
	)

	// The plan-scope note under the hero debt-free line (e.g. "excludes $153,720").
	rule(".debt-hero-note",
		fontSize("var(--font-size-sm)"),
		prop("margin", "var(--space-1) 0 0"),
	)

	// --- Watch-outs: severity-railed alert cards ---
	rule(".debt-alerts",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-3)"),
	)
	rule(".debt-alert",
		position("relative"),
		display("flex"),
		alignItems("flex-start"),
		gap("var(--space-3)"),
		padding("var(--space-4) var(--space-4) var(--space-4) var(--space-5)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--bg-elev) 48%, transparent)"),
	)
	// A colored left rail per severity — the same "how hot" cue as the ladder cards.
	rule(".debt-alert-rail",
		position("absolute"),
		left("0"),
		top("0"),
		bottom("0"),
		width("5px"),
		prop("border-top-left-radius", "var(--radius-lg)"),
		prop("border-bottom-left-radius", "var(--radius-lg)"),
		background("var(--accent)"),
	)
	rule(".debt-alert-critical",
		borderColor("color-mix(in srgb, var(--danger) 45%, var(--border))"),
		background("color-mix(in srgb, var(--danger) 7%, var(--bg-elev))"),
	)
	rule(".debt-alert-critical .debt-alert-rail",
		background("var(--danger)"),
	)
	rule(".debt-alert-critical .debt-alert-icon",
		color("var(--danger)"),
	)
	rule(".debt-alert-watch",
		borderColor("color-mix(in srgb, #f59e0b 45%, var(--border))"),
		background("color-mix(in srgb, #f59e0b 6%, var(--bg-elev))"),
	)
	rule(".debt-alert-watch .debt-alert-rail",
		background("#f59e0b"),
	)
	rule(".debt-alert-watch .debt-alert-icon",
		color("#f59e0b"),
	)
	rule(".debt-alert-info .debt-alert-rail",
		background("var(--accent)"),
	)
	rule(".debt-alert-info .debt-alert-icon",
		color("var(--accent)"),
	)
	rule(".debt-alert-icon",
		prop("flex", "0 0 auto"),
		display("inline-flex"),
		prop("margin-top", "var(--space-1)"),
	)
	rule(".debt-alert-body",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		minWidth("0"),
	)
	rule(".debt-alert-title",
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-lg)"),
		color("var(--text)"),
	)
	rule(".debt-alert-text",
		fontSize("var(--font-size-md)"),
		lineHeight("1.5"),
		margin("0"),
	)
	// The all-clear state — calm, not empty.
	rule(".debt-allclear",
		display("flex"),
		alignItems("center"),
		gap("var(--space-4)"),
		padding("var(--space-4) var(--space-4)"),
		border("1px solid color-mix(in srgb, var(--accent) 30%, var(--border))"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--accent) 6%, var(--bg-elev))"),
	)
	rule(".debt-allclear-icon",
		color("var(--accent)"),
		display("inline-flex"),
		prop("flex", "0 0 auto"),
	)
	rule(".debt-allclear-title",
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-lg)"),
	)
	rule(".debt-allclear-text",
		fontSize("var(--font-size-md)"),
		lineHeight("1.5"),
		margin("var(--space-1) 0 0"),
	)

	// --- Strategy tuner ---
	rule(".debt-tuner-grid",
		display("grid"),
		gridTemplateColumns("1fr 1fr"),
		gap("var(--space-5)"),
		prop("margin-top", "var(--space-3)"),
	)
	rule(".debt-tuner-block",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		minWidth("0"),
	)
	rule(".debt-tuner-label",
		fontSize("var(--font-size-xs)"),
		prop("text-transform", "uppercase"),
		letterSpacing("0.06em"),
	)
	// Segmented method picker — two tactile buttons, active one accent-tinted.
	rule(".seg",
		display("flex"),
		gap("var(--space-2)"),
	)
	rule(".seg-btn",
		prop("flex", "1 1 0"),
		display("flex"),
		flexDirection("column"),
		gap("var(--space-1)"),
		alignItems("flex-start"),
		padding("var(--space-3) var(--space-3)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--bg-elev) 40%, transparent)"),
		cursor("pointer"),
		prop("text-align", "left"),
		transition("border-color var(--motion-base) var(--ease-standard), background var(--motion-base) var(--ease-standard), transform var(--motion-base) var(--ease-standard)"),
	)
	rule(".seg-btn:hover",
		borderColor("color-mix(in srgb, var(--accent) 40%, var(--border))"),
		transform("translateY(-1px)"),
	)
	rule(".seg-btn.is-active",
		borderColor("color-mix(in srgb, var(--accent) 70%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 14%, var(--bg-elev))"),
	)
	rule(".seg-btn-title",
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-lg)"),
		color("var(--text)"),
	)
	rule(".seg-btn-sub",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		lineHeight("1.3"),
	)
	// Extra-payment stepper.
	rule(".debt-stepper",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	rule(".debt-step-btn",
		prop("flex", "0 0 auto"),
		display("inline-flex"),
		alignItems("center"),
		justifyContent("center"),
		width("2.5rem"),
		height("2.5rem"),
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-medium)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--bg-elev) 55%, transparent)"),
		color("var(--text)"),
		cursor("pointer"),
		transition("border-color var(--motion-base) var(--ease-standard), background var(--motion-base) var(--ease-standard)"),
	)
	rule(".debt-step-btn:hover",
		borderColor("color-mix(in srgb, var(--accent) 45%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 10%, var(--bg-elev))"),
	)
	rule(".debt-step-input",
		width("7.5rem"),
		prop("text-align", "center"),
		fontVariantNumeric("tabular-nums"),
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".debt-tuner-chips",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	// Small pill buttons beside the stepper (Suggest / Clear).
	rule(".chip-btn",
		display("inline-flex"),
		alignItems("center"),
		padding("var(--space-1) var(--space-3)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text-dim)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-pill)"),
		background("color-mix(in srgb, var(--bg-elev) 45%, transparent)"),
		cursor("pointer"),
		transition("border-color var(--motion-base) var(--ease-standard), color var(--motion-base) var(--ease-standard), background var(--motion-base) var(--ease-standard)"),
	)
	rule(".chip-btn:hover",
		color("var(--text)"),
		borderColor("color-mix(in srgb, var(--accent) 45%, var(--border))"),
		background("color-mix(in srgb, var(--accent) 10%, var(--bg-elev))"),
	)
	// Live readout row + impact callout.
	rule(".debt-tuner-stats",
		display("flex"),
		flexWrap("wrap"),
		gap("var(--space-2)"),
		prop("margin-top", "var(--space-4)"),
	)
	rule(".debt-tuner-impact",
		prop("margin", "var(--space-3) 0 0"),
		padding("var(--space-3) var(--space-4)"),
		borderRadius("var(--radius-lg)"),
		border("1px solid color-mix(in srgb, var(--accent) 30%, var(--border))"),
		borderLeft("3px solid var(--accent)"),
		background("color-mix(in srgb, var(--accent) 7%, var(--bg-elev))"),
		fontSize("var(--font-size-md)"),
		lineHeight("1.5"),
	)
	rule(".debt-tuner-impact.muted",
		border("var(--border-dashed)"),
		background("transparent"),
		color("var(--text-dim)"),
	)

	// --- Teaching accordion ---
	rule(".debt-learn",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		prop("margin-top", "var(--space-2)"),
	)
	rule(".debt-learn-item",
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("color-mix(in srgb, var(--bg-elev) 40%, transparent)"),
		overflow("hidden"),
	)
	rule(".debt-learn-q",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		padding("var(--space-3) var(--space-4)"),
		cursor("pointer"),
		fontWeight("var(--font-weight-semibold)"),
		fontSize("var(--font-size-lg)"),
		color("var(--text)"),
		prop("list-style", "none"),
	)
	rule(".debt-learn-q::-webkit-details-marker",
		display("none"),
	)
	// A rotating chevron marker built from a border triangle.
	rule(".debt-learn-q::after",
		prop("content", "''"),
		prop("flex", "0 0 auto"),
		width("0.5rem"),
		height("0.5rem"),
		prop("border-right", "2px solid var(--text-dim)"),
		prop("border-bottom", "2px solid var(--text-dim)"),
		transform("rotate(45deg)"),
		transition("transform var(--motion-base) var(--ease-standard)"),
	)
	rule("details[open] > .debt-learn-q::after",
		transform("rotate(-135deg)"),
	)
	rule("details[open] > .debt-learn-q",
		color("var(--accent)"),
	)
	rule(".debt-learn-a",
		prop("margin", "0"),
		padding("0 var(--space-4) var(--space-4)"),
		fontSize("var(--font-size-md)"),
		lineHeight("1.65"),
	)

	// Stack the tuner columns on narrow content widths (pane-not-viewport, so keyed
	// off the content column like the rest of the surface — see breakpoints.go).
	ruleContentMax(contentGrid4, ".debt-tuner-grid",
		gridTemplateColumns("1fr"),
		gap("var(--space-4)"),
	)
}
