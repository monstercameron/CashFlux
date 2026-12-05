// SPDX-License-Identifier: MIT

package styles

// registerReviewInboxSurface emits the transaction Review inbox (CG-S2): a
// focused triage card with a progress bar, the transaction under review, a
// category picker + one-click suggestion, and the step actions. Theme tokens
// only, so it tracks light/dark.
func registerReviewInboxSurface() {
	rule(".rvw, .rvw button, .rvw input, .rvw select, .rvw textarea",
		fontFamily("var(--font-sans)"),
	)
	rule(".rvw",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-4)"),
		padding("var(--space-5)"),
	)

	// Progress: a count line over a slim accent-filled track.
	rule(".rvw-progress",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".rvw-progress-count",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text-dim)"),
	)
	rule(".rvw-progress-track",
		height("6px"),
		borderRadius("var(--radius-pill)"),
		background("var(--bg-elev)"),
		overflow("hidden"),
	)
	rule(".rvw-progress-fill",
		height("100%"),
		minWidth("4px"), // never render as an invisible sliver at "1 of N"
		background("var(--accent)"),
		borderRadius("var(--radius-pill)"),
		transition("width var(--motion-base) var(--ease-standard)"),
	)

	// A quiet cross-link under the progress bar to /rules when ready-made rule
	// suggestions exist — low-key, one small line, with an inline accent link.
	rule(".rvw-rules-link",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)
	rule(".rvw-rules-link-btn",
		border("none"),
		background("transparent"),
		padding("0"),
		color("var(--accent)"),
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		cursor("pointer"),
		textDecoration("underline"),
	)

	// The transaction under review.
	rule(".rvw-card",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
		padding("var(--space-4)"),
		border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"),
		background("var(--bg-card)"),
	)
	rule(".rvw-card-top",
		display("flex"),
		alignItems("center"),
		justifyContent("space-between"),
		gap("var(--space-2)"),
	)
	rule(".rvw-reason",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		padding("var(--space-1) var(--space-2)"),
		borderRadius("var(--radius-pill)"),
		whiteSpace("nowrap"),
	)
	rule(".rvw-reason.is-uncat",
		color("var(--warn)"),
		background("color-mix(in srgb, var(--warn) 15%, transparent)"),
	)
	rule(".rvw-reason.is-flagged",
		color("var(--accent)"),
		background("color-mix(in srgb, var(--accent) 15%, transparent)"),
	)
	rule(".rvw-date",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		whiteSpace("nowrap"),
	)
	rule(".rvw-payee",
		fontSize("var(--font-size-2xl)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
		overflowWrap("anywhere"),
	)
	// The raw bank descriptor, shown small + muted under the cleaned name so the
	// user still sees the literal string without it dominating the card.
	rule(".rvw-rawpayee",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
		fontVariantNumeric("tabular-nums"),
		overflowWrap("anywhere"),
	)
	rule(".rvw-meta",
		display("flex"),
		alignItems("baseline"),
		gap("var(--space-3)"),
		flexWrap("wrap"),
	)
	rule(".rvw-amount",
		fontSize("var(--font-size-2xl)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
		color("var(--text)"),
	)
	rule(".rvw-amount.is-income", color("var(--accent)"))
	rule(".rvw-acct",
		fontSize("var(--font-size-xs)"),
		color("var(--text-dim)"),
	)

	// Category picker + one-click suggestion chip.
	rule(".rvw-assign",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".rvw-assign-label",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		color("var(--text-dim)"),
	)
	rule(".rvw-suggest",
		display("inline-flex"),
		alignItems("center"),
		alignSelf("flex-start"),
		gap("var(--space-2)"),
		padding("var(--space-2) var(--space-3)"),
		borderRadius("var(--radius-pill)"),
		border("1px solid color-mix(in srgb, var(--accent) 40%, transparent)"),
		background("color-mix(in srgb, var(--accent) 10%, transparent)"),
		color("var(--accent)"),
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		cursor("pointer"),
		transition("background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".rvw-suggest:hover",
		background("color-mix(in srgb, var(--accent) 18%, transparent)"),
	)
	// The evidence behind a SMART suggestion ("you filed 6 of 7 here"). Subordinate
	// to the category name but still legible: it is what lets the user judge the
	// suggestion instead of trusting it, so it must not read as a tooltip.
	rule(".rvw-suggest-why",
		color("var(--text-dim)"),
		fontWeight("var(--font-weight-regular)"),
		fontSize("var(--font-size-xs)"),
		paddingLeft("var(--space-2)"),
		borderLeft("1px solid color-mix(in srgb, var(--accent) 30%, transparent)"),
		marginLeft("var(--space-1)"),
	)

	// The SMART (deterministic) suggestion and the SMART+ (AI) button sit on one
	// wrapping row so they read as sibling quick-picks under the category select.
	rule(".rvw-sugg-row",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	// SMART+ AI button — a distinct accent-outlined pill with the branded AI glyph.
	rule(".rvw-ai",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		padding("var(--space-2) var(--space-3)"),
		borderRadius("var(--radius-pill)"),
		border("1px solid color-mix(in srgb, var(--accent) 45%, transparent)"),
		background("transparent"),
		color("var(--accent)"),
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-semibold)"),
		cursor("pointer"),
		transition("background var(--motion-fast) var(--ease-standard)"),
	)
	rule(".rvw-ai:hover",
		background("color-mix(in srgb, var(--accent) 12%, transparent)"),
	)
	rule(".rvw-ai[aria-disabled=\"true\"]",
		opacity("0.6"),
		pointerEvents("none"),
	)
	rule(".rvw-ai-err",
		fontSize("var(--font-size-xs)"),
		color("var(--danger)"),
	)

	// "Also apply to N others from this merchant" — a quiet opt-in under the picker.
	rule(".rvw-similar",
		display("flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		fontSize("var(--font-size-md)"),
		color("var(--text-dim)"),
		cursor("pointer"),
	)
	rule(".rvw-similar input",
		width("1rem"),
		height("1rem"),
		accentColor("var(--accent)"),
		cursor("pointer"),
	)

	// Step actions: a dominant primary confirm, then a quiet secondary skip.
	rule(".rvw-actions",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		marginTop("var(--space-1)"),
	)
	rule(".rvw-commit",
		flex("1 1 auto"),
	)
	// Disarmed until a category is chosen — dimmed, but still clickable: an
	// unarmed click surfaces "choose a category first" (QA CF-02 saw a silently
	// inert primary action and read the whole inbox as stuck).
	rule(".rvw-commit.is-disabled",
		opacity("var(--disabled-opacity)"),
		cursor("not-allowed"),
	)

	// All-caught-up state.
	rule(".rvw-done",
		display("flex"),
		flexDirection("column"),
		alignItems("center"),
		textAlign("center"),
		gap("var(--space-3)"),
		padding("var(--space-6) var(--space-4)"),
	)
	rule(".rvw-done-icon",
		color("var(--accent)"),
	)
	rule(".rvw-done-title",
		fontSize("var(--font-size-2xl)"),
		fontWeight("var(--font-weight-semibold)"),
		color("var(--text)"),
	)
	rule(".rvw-done-sub",
		fontSize("var(--font-size-md)"),
		color("var(--text-dim)"),
		maxWidth("32ch"),
	)
}
