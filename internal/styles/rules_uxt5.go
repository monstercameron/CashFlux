// SPDX-License-Identifier: MIT

package styles

// registerUXT5 keeps transaction metadata quiet, anchored, and brief.
func registerUXT5() {
	rule(".txn-row-info",
		width("24px"), height("24px"), flex("0 0 24px"),
		padding("0"), border("0"), borderRadius("var(--radius-pill)"),
		background("transparent"), color("var(--text-dim)"),
		fontSize("var(--font-size-lg)"), lineHeight("1"), cursor("pointer"),
	)
	rule(".txn-row-info-wrap", position("relative"), flex("0 0 24px"), width("24px"), height("24px"))
	rule(".txn-row-info-text",
		display("block"), flex("1 0 100%"), maxWidth("100%"), marginTop("var(--space-1)"),
		fontSize("var(--font-size-xs)"), lineHeight("1.3"), fontWeight("var(--font-weight-regular)"), color("var(--text-dim)"),
	)
	rule(".txn-table td.row-desc-cell .row-desc-inner",
		flexDirection("column"), alignItems("stretch"), gap("0"),
	)
	rule(".txn-table td.row-desc-cell .txn-desc-mainline",
		display("flex"), flexWrap("nowrap"), alignItems("center"), gap("var(--space-2)"), minWidth("0"), width("100%"),
	)
	rule(".txn-table td.row-desc-cell .txn-desc-tags",
		alignSelf("center"), minWidth("0"), maxWidth("100%"), flex("0 1 auto"),
	)
	rule(".txn-row-info:hover, .txn-row-info:focus-visible",
		background("var(--hover)"), color("var(--text)"),
	)
	// The popover's card is the shared overlay surface, so this only lays out its contents in flow.
	rule(".txn-row-info-popover",
		display("flex"), flexDirection("column"), gap("var(--space-2)"),
		width("max-content"), maxWidth("22rem"), padding("var(--space-2)"),
	)
	rule(".txn-transfer-category",
		display("block"), maxWidth("100%"), overflow("hidden"),
		textOverflow("ellipsis"), whiteSpace("nowrap"),
	)
	rule(".txn-count-upcoming", position("relative"))
	rule(".txn-upcoming-popover",
		position("absolute"), top("calc(100% + 6px)"), left("0"), zIndex("var(--z-lift)"),
		width("max-content"), maxWidth("min(30rem, calc(100vw - 2rem))"),
		padding("var(--space-3)"), border("var(--border-hairline)"),
		borderRadius("var(--radius-lg)"), background("var(--bg-elev)"),
		boxShadow("0 8px 24px rgba(0,0,0,.22)"),
	)
	rule(".txn-row-flash", animation("txn-row-flash 150ms ease-out"))
	rawBlock("@keyframes txn-row-flash{0%{background-color:var(--accent-soft)}100%{background-color:transparent}}")
	ruleMedia("(prefers-reduced-motion: reduce)", ".txn-row-flash", animation("none"))
}
