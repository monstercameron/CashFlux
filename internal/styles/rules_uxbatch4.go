// SPDX-License-Identifier: MIT

package styles

// registerUxbatch4 holds the CSS for UX review batch #4 (subscriptions/bills
// kebab overflow, notifications destructive parity, settings alert thresholds).
// It must be registered AFTER registerGenerated() so its rules win the cascade
// over the base .toggle-row declarations they refine.
func registerUxbatch4() {
	// The ⋯ menu's relocated ambient cluster (activity stamp + smart peek) sits
	// under a small caption and a hairline, separated from the labeled rows
	// below (UI/UX task #25).
	rule(".tb-more-quick-wrap",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-1)"),
		prop("padding", "var(--space-1) var(--space-3) var(--space-2)"),
		prop("border-bottom", "var(--border-subtle-line)"),
		prop("margin-bottom", "var(--space-1)"),
	)
	rule(".tb-more-quick-label",
		prop("letter-spacing", "0.05em"),
		prop("text-transform", "uppercase"),
		prop("font-size", "var(--font-size-xs)"),
	)

	// The gwc DEV RUNNER's floating status bubble (never present in production
	// builds) parks itself bottom-left — exactly over the rail footer's privacy
	// assurance, which the UI/UX review misread as truncated copy (task #11).
	// Development happens on `gwc dev` all day, so shepherd the bubble to the
	// right edge, above the back-to-top FAB's corner.
	// !important: the runner positions the bubble via inline styles.
	rule("#gwc-status-icon",
		prop("left", "auto !important"),
		prop("right", "18px !important"),
		prop("bottom", "84px !important"),
		// The clearance rule below only reserves space at the very END of a
		// page's scroll — mid-scroll, the fixed corner still parks on top of
		// whatever card/control happens to occupy that 50x50 spot (e.g. the
		// dashboard's Monthly recap card), which reads as "overlaps content and
		// controls" even on a page that's nowhere near its end. Ghost it at rest
		// and restore full visibility only on hover/focus, so it never occludes
		// what's under it except while the dev is actually looking at it.
		prop("opacity", "0.35 !important"),
		prop("transform", "scale(0.7) !important"),
		prop("transform-origin", "bottom right"),
		prop("transition", "opacity var(--motion-fast) var(--ease-standard), transform var(--motion-fast) var(--ease-standard) !important"),
	)
	rule("#gwc-status-icon:hover, #gwc-status-icon:focus-visible",
		prop("opacity", "1 !important"),
		prop("transform", "scale(1) !important"),
	)

	// When that dev-runner bubble is present it parks at bottom:84px on the right,
	// overhanging the last row of a scrolled-to-the-end page — it permanently covered
	// end-of-page controls (the dashboard "Resolve" button, Assistant "Dismiss" links,
	// transaction-row kebabs, the Alerts "Unusually large transaction" toggle, the
	// year-planner "Scenarios" button; UI/UX task #1). Give the main scroll region
	// extra bottom clearance so end content always clears the bubble. Gated on the
	// bubble's presence via :has(), so production (no bubble) keeps its lean padding.
	rule("body:has(#gwc-status-icon) main.cf-scroll",
		prop("padding-bottom", "var(--space-8)"),
	)

	// Settings → Alerts → Quiet hours (task #7): the "From"/"Until" rows reused the
	// bare `.toggle-row` (space-between + a width:100% `.set-input`), so the full-width
	// time input butted flush against its label with no gap. Left-align the row, add a
	// consistent gap, align the two labels to a shared width, and let the time input
	// size to its content — matching the calm rhythm of the other settings rows.
	rule("[data-testid=\"settings-quiet-hours\"] .toggle-row",
		prop("justify-content", "flex-start"),
		prop("gap", "var(--space-3)"),
	)
	rule("[data-testid=\"settings-quiet-hours\"] .toggle-row > span",
		prop("flex", "none"),
		prop("min-width", "3rem"),
	)
	rule("[data-testid=\"settings-quiet-hours\"] .toggle-row .set-input",
		prop("width", "auto"),
		prop("flex", "none"),
		prop("min-width", "9rem"),
	)

	// The rail's nav list scrolls above the pinned Cloud/household/footer block,
	// but nothing SAID so — an expanded section's last items (e.g. the active
	// "Planning") sat half-cut at the invisible scroll boundary and read as
	// hidden behind the Cloud card (UI/UX task #4). Two affordances: a thin,
	// always-available scrollbar on the list, and a hairline seam before the
	// pinned block so "the list ends here, below is pinned" is explicit.
	rule(".rail-nav",
		prop("scrollbar-width", "thin"),
		prop("scrollbar-color", "color-mix(in srgb, var(--text) 22%, transparent) transparent"),
		prop("scrollbar-gutter", "stable"),
	)
	rule(".rail-nav + *",
		prop("border-top", "var(--border-subtle-line)"),
	)

	// The Budget-settings popover's method select truncated its own value
	// ("Simple (per-category limits") at the 240px menu width (UI/UX task #6).
	// Registered after registerBudgetRefine, so this wins the min-width.
	rule(".bud-set-menu",
		prop("min-width", "290px"),
	)

	// Settings → Alerts (review #29): the per-rule threshold input used a bare
	// `.toggle-row`, which is `justify-content: space-between` — so the number input
	// floated to the far right edge, a screen-width from its "$"/"days" label. Give
	// the threshold row its own compact, left-aligned layout indented under the alert
	// toggle it belongs to, matching the "Freshness reminders" (.rate-row) rows. The
	// compound `.toggle-row.alert-thresh-row` selector outranks the base `.toggle-row`
	// regardless of registration order; the shared `.toggle-row .rate-in` 90px width
	// rule still applies because the row keeps its `toggle-row` class.
	rule(".toggle-row.alert-thresh-row",
		prop("justify-content", "flex-start"),
		prop("gap", "var(--space-3)"),
		prop("padding", "var(--space-1) 0 var(--space-2) var(--space-5)"),
		prop("border-bottom", "none"),
		prop("font-size", "var(--font-size-md)"),
	)
}
