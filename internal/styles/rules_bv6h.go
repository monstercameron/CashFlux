// SPDX-License-Identifier: MIT

package styles

// registerBV6H applies the budget campaign's type scale, contrast and target sizing.
func registerBV6H() {
	rule(".bento-budgets h1, .bento-budgets .budlist-title", fontSize("var(--font-size-xl)"), fontWeight("var(--font-weight-semibold)"))
	rule(".bento-budgets h2, .bento-budgets .brc-head", fontSize("var(--font-size-lg)"), fontWeight("var(--font-weight-semibold)"))
	rule(".bento-budgets .budget-crow-name, .bento-budgets .budget-name", fontSize("var(--font-size-md)"), fontWeight("var(--font-weight-semibold)"))
	rule(".bento-budgets .budget-crow-amt, .bento-budgets .budget-crow-left, .bento-budgets .budget-card-loader-figs", fontSize("var(--font-size-md)"), fontWeight("var(--font-weight-medium)"), fontVariantNumeric("tabular-nums"))
	rule(".bento-budgets .budget-sub, .bento-budgets .budget-crow-chip, .bento-budgets .bud-set-lbl, .bento-budgets .bud-set-hint, .bento-budgets .brc-meta", fontSize("var(--font-size-xs)"), fontWeight("var(--font-weight-regular)"))
	rule(".bento-budgets .bud3-attention-link", color("#28613f"))
	rule(".bento-budgets .budget-agemoney-head .smart-tip-wrap button", minWidth("32px"), minHeight("32px"), gap("var(--space-1)"), padding("0 var(--space-2)"))
	rule(".bento-budgets .budget-agemoney-head .smart-tip-wrap button::after", content("\"Why?\""), fontSize("var(--font-size-xs)"), fontWeight("var(--font-weight-medium)"), color("var(--text)"))
	rule(".bento-budgets .budget-crow-actions", order("2"))
	rule(".bento-budgets .brc-excluded-list", margin("0"), paddingLeft("var(--space-5)"), color("var(--text)"))
	rule(".bento-budgets .brc-excluded-list li", fontSize("var(--font-size-md)"), lineHeight("1.4"))
	rule(".bento-budgets .budget-unbudgeted-chips", listStyle("none"), margin("0"), padding("0"), display("flex"), flexWrap("wrap"), gap("var(--space-2)"))
	rule(".bento-budgets .brc-rows", listStyle("none"), margin("0"), padding("0"))
	rule(".bento-budgets .budget-unbudgeted-title", margin("0"), fontSize("var(--font-size-lg)"), fontWeight("var(--font-weight-semibold)"))
	rule(".bento-budgets .brc-section-title", margin("0"), fontSize("var(--font-size-lg)"), fontWeight("var(--font-weight-semibold)"))
	// A full card has room for the rollover words, so its glyph shape stays hidden
	// rather than sitting beside the pill as a second control.
	rule(".budget-grid .budget-rollover-badge .budget-goalglyph", display("none"))
}
