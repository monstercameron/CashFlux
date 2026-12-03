// SPDX-License-Identifier: MIT

package styles

// registerBud2Surface emits the compact Budgets status strip and responsive
// toolbar rules. Register it last so the focused page refinements win the cascade.
func registerBud2Surface() {
	rule(".bud2-status-details", marginTop("var(--space-2)"))
	rule(".bud2-status-details > summary",
		minHeight("32px"),
		padding("var(--space-2) var(--space-1)"),
		color("var(--muted)"),
		cursor("pointer"),
		fontSize("var(--font-size-sm)"),
	)
	rule(".bud2-member-lens",
		display("inline-flex"),
		alignItems("center"),
		gap("var(--space-2)"),
		minWidth("0"),
	)
	rule(".bud2-member-share",
		margin("var(--space-1) 0 0"),
		fontSize("var(--font-size-xs)"),
		color("var(--muted)"),
	)
	rule(".bud2-tools-menu",
		maxHeight("min(70vh, 42rem)"),
		overflowY("auto"),
		prop("overscroll-behavior", "contain"),
	)
	rule(".sample-banner",
		flexShrink("0"),
		maxWidth("none"),
	)
	ruleMedia("(max-width: 640px)", ".budgets-tb .filter-toolbar-actions",
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-2)"),
	)
	ruleMedia("(max-width: 640px)", "main.cf-scroll",
		prop("padding-bottom", "calc(7.5rem + env(safe-area-inset-bottom, 0px))"),
	)
}
