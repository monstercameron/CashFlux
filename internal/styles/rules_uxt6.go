// SPDX-License-Identifier: MIT

package styles

// registerUXT6 quiets the Review intro and keeps the filter sheet to one scroll area.
func registerUXT6() {
	rule(".rvs-intro", marginBottom("var(--space-4)"))
	rule(".rvs-intro-title",
		margin("0 0 var(--space-1)"),
		fontFamily("var(--font-sans)"),
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		lineHeight("1.25"),
	)
	rule(".rvs-intro-count",
		margin("0"),
		color("var(--text-dim)"),
		fontSize("var(--font-size-md)"),
		lineHeight("1.4"),
	)
	rule(".rvs-dot.is-look, .rvs-tier.is-look .rvs-tier-mark",
		background("var(--text-faint)"),
	)
	rule(".rvs-grp.is-focus .rvs-grp-row",
		outline("2px solid var(--accent)"),
		outlineOffset("-2px"),
	)
	rule(".filter-inline-panel.filter-sheet",
		overflowY("auto"),
	)
	rule(".filter-inline-panel.filter-sheet .filter-inline-body",
		flex("0 0 auto"),
		minHeight("auto"),
		overflow("visible"),
	)
}
