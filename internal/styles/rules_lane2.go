// SPDX-License-Identifier: MIT

package styles

// registerLane2Dashboard styles the 2026-07-17 dashboard-defaults pass (#76):
// the focused-mode hero compaction, the calm-by-default bento (rearranging
// chrome only in edit-layout mode), the Daily check-in recommendation strip,
// the bills "View all" row, and the Needs-attention money/household grouping.
// Registered after registerGenerated() so equal-specificity refinements win.
func registerLane2Dashboard() {
	// --- Focused-mode hero: ~30% shorter while a curated Focus view is active.
	// The sparkline is the hero's tallest optional block; a focus view is about
	// the day's few decisions, not the six-month trend (it stays on the trend
	// widget and the full view).
	rule(".home-hero--focused .home-hero-spark",
		display("none"),
	)
	rule(".home-hero--focused",
		paddingTop("var(--space-4)"),
		paddingBottom("var(--space-4)"),
	)
	rule(".home-hero--focused .home-hero-top",
		marginBottom("var(--space-1)"),
	)
	rule(".home-hero--focused .home-hero-greeting",
		fontSize("var(--font-size-xl)"),
	)
	rule(".home-hero--focused .home-hero-nw-fig",
		fontSize("var(--font-size-hero)"),
	)
	rule(".home-hero--focused .home-hero-main",
		marginBottom("var(--space-2)"),
	)
	rule(".home-hero--focused .home-hero-stats",
		marginTop("var(--space-2)"),
		marginBottom("var(--space-2)"),
	)

	// --- Calm-by-default bento (#76): outside explicit edit-layout mode the
	// drag grips and resize handles are gone, not merely dimmed. (Pointer drag
	// is disabled attribute-side in the widget shell; keyboard grab/move stays.)
	rule(`.bento[data-layout-edit="off"] .w .grip`,
		display("none"),
	)
	rule(`.bento[data-layout-edit="off"] .rz`,
		display("none"),
	)
	// In edit mode the grips read as always-present affordances, not hover chrome.
	rule(`.bento[data-layout-edit="on"] .w`,
		borderStyle("dashed"),
	)

	// --- Daily check-in recommendation strip: one quiet line under the hero
	// actions, reading as a suggestion rather than a banner.
	rule(".dash-daily-nudge",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
		marginTop("var(--space-3)"),
		padding("var(--space-2) var(--space-3)"),
		border("var(--border-dashed)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-elev)"),
	)
	rule(".dash-daily-nudge-text",
		fontSize("var(--font-size-md)"),
		color("var(--text-dim)"),
	)

	// --- Bills glance: the trailing "View all N bills" row.
	rule(".dash-view-all",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-1)"),
		marginTop("var(--space-2)"),
		padding("var(--space-1) 0"),
		border("none"),
		background("transparent"),
		color("var(--accent)"),
		fontSize("var(--font-size-sm)"),
		cursor("pointer"),
	)
	rule(".dash-view-all:hover",
		textDecoration("underline"),
	)

	// --- #62: the "Continue where you left off" resume card — a quiet band
	// between the hero and the bento, in the catch-up card's vocabulary.
	rule(".resume-card",
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-card)"),
		padding("var(--space-3) var(--space-4)"),
		margin("var(--space-3) 0"),
	)
	rule(".resume-card-head",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		marginBottom("var(--space-2)"),
		fontSize("var(--font-size-md)"),
	)
	rule(".resume-dismiss",
		border("none"),
		background("transparent"),
		color("var(--text-faint)"),
		fontSize("var(--font-size-xl)"),
		cursor("pointer"),
		padding("0 var(--space-1)"),
	)
	rule(".resume-dismiss:hover",
		color("var(--text)"),
	)
	rule(".resume-rows",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".resume-row",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
	)
	rule(".resume-row-text",
		fontSize("var(--font-size-md)"),
		color("var(--text-dim)"),
	)

	// --- Needs attention: money vs household grouping.
	rule(".attention-groups",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".attn-group-label",
		display("block"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
		letterSpacing("0.1em"),
		textTransform("uppercase"),
		color("var(--text-faint)"),
		marginBottom("var(--space-1)"),
	)
	// In the 4×1 chips tile the labels flow INLINE with the chips (a stacked
	// section pair clips at the 152px tile edge).
	rule(".attn-group-label--inline",
		display("inline-flex"),
		alignItems("center"),
		alignSelf("center"),
		marginBottom("0"),
		marginRight("var(--space-1)"),
	)
}
