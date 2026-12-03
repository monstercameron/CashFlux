// SPDX-License-Identifier: MIT

package styles

// registerMobileShell emits the phone-shell rules (390×844): the top bar wraps
// its context strip onto its own row instead of crushing title/chips into
// overlapping zero-width boxes; the icon-only rail hides the prose that can't
// survive a 56px column and is REMOVED entirely below the tab-bar breakpoint
// so the two navigation systems never coexist (UX-01); and the bottom bar is
// five fixed slots plus a floating quick-add and a More bottom sheet. Theme
// tokens only.
func registerMobileShell() {
	// ── Top bar: two-row layout on phones ────────────────────────────────────
	ruleMedia("(max-width: 640px)", ".topbar",
		flexWrap("wrap"),
		height("auto"),
		rowGap("var(--space-1)"),
		paddingTop("var(--space-2)"),
		paddingBottom("var(--space-2)"),
	)
	// Row 1 = title + actions; row 2 = the context strip, full-width and
	// horizontally scrollable (period control, sample chip, updated stamp).
	ruleMedia("(max-width: 640px)", ".topbar .tb-title",
		order("0"),
		flex("1 1 auto"),
	)
	ruleMedia("(max-width: 640px)", ".topbar .tb-actions",
		order("1"),
		marginLeft("auto"),
	)
	ruleMedia("(max-width: 640px)", ".topbar .tb-context",
		order("2"),
		flexBasis("100%"),
		minWidth("100%"),
		overflowX("auto"),
		overflowY("hidden"),
		flexShrink("0"),
		scrollbarWidth("none"),
	)

	// ── Icon-only rail: no prose in a 56px column ────────────────────────────
	ruleMedia("(max-width: 768px)", "aside.rail .rail-foot-info, aside.rail .ws-switch-head, aside.rail .ws-switch-value",
		display("none"),
	)
	// The workspace-switch trigger with its text hidden is just an unlabeled
	// dark block under the logo — hide the whole control in icon-rail mode.
	ruleMedia("(max-width: 768px)", "aside.rail .ws-switch",
		display("none"),
	)
	// Below the tab-bar breakpoint the rail goes away completely: the bottom
	// bar is the ONLY navigation, so no dual-nav and no dead 56px column.
	ruleMedia("(max-width: 640px)", "aside.rail",
		display("none !important"),
	)

	// ── Floating quick-add above the bar ─────────────────────────────────────
	rule(".mobile-tab-fab",
		display("none"),
	)
	ruleMedia("(max-width: 640px)", ".mobile-tab-fab",
		display("flex"),
		alignItems("center"),
		justifyContent("center"),
		position("fixed"),
		right("16px"),
		bottom("calc(56px + env(safe-area-inset-bottom, 0px) + 16px)"),
		width("52px"),
		height("52px"),
		borderRadius("var(--radius-pill)"),
		border("0"),
		background("var(--accent, #2e8b57)"),
		color("#fff"),
		boxShadow("0 4px 14px rgba(0, 0, 0, 0.35)"),
		cursor("pointer"),
		zIndex("var(--z-sticky)"),
	)

	// ── More bottom sheet + backdrop ─────────────────────────────────────────
	rule(".mobile-more-backdrop, .mobile-more-sheet",
		display("none"),
	)
	ruleMedia("(max-width: 640px)", ".mobile-more-backdrop",
		display("block"),
		position("fixed"),
		inset("0"),
		background("rgba(0, 0, 0, 0.45)"),
		zIndex("var(--z-sticky)"),
	)
	ruleMedia("(max-width: 640px)", ".mobile-more-sheet",
		display("flex"),
		flexDirection("column"),
		position("fixed"),
		left("0"),
		right("0"),
		bottom("calc(56px + env(safe-area-inset-bottom, 0px))"),
		background("var(--bg-elev, #1a1a1d)"),
		borderTop("1px solid var(--border, #2a2a2c)"),
		borderRadius("var(--radius-lg) var(--radius-lg) 0 0"),
		padding("var(--space-2) 0 var(--space-3)"),
		maxHeight("60vh"),
		overflowY("auto"),
		zIndex("var(--z-sticky)"),
		boxShadow("0 -8px 24px rgba(0, 0, 0, 0.35)"),
	)
	ruleMedia("(max-width: 640px)", ".mobile-sheet-item",
		display("flex"),
		alignItems("center"),
		gap("var(--space-3)"),
		padding("var(--space-3) var(--space-4)"),
		minHeight("48px"),
		color("var(--text, #f4f4f5)"),
		fontSize("var(--font-size-md)"),
		textDecoration("none"),
		cursor("pointer"),
	)
	ruleMedia("(max-width: 640px)", ".mobile-sheet-item.active",
		color("var(--accent, #2e8b57)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	// At 320px each of the five slots is only 64px wide — "Transactions" needs
	// a slightly smaller label to fit without clipping.
	ruleMedia("(max-width: 360px)", ".mobile-tabbar .mobile-tab-label",
		fontSize("var(--font-size-xs)"),
		letterSpacing("0"),
	)
}
