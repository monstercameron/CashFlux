// SPDX-License-Identifier: MIT

package styles

// registerTV8F brings the Transactions dialog surfaces onto one type scale and
// gives Quick-Add the same desktop field width as the edit panel.
func registerTV8F() {
	rule(".cf-overlay__surface--modal, .cf-overlay__surface--sheet, .flip-back, .rvs",
		fontFamily("var(--font-sans)"),
	)
	rule(".cf-overlay__surface--modal, .cf-overlay__surface--sheet, .flip-back",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-regular)"),
	)
	rule(".cf-overlay__title, .flip-back .set-h h3, .rvs .rvs-intro-title, .cf-dialog-title",
		fontFamily("var(--font-sans)"),
		fontSize("var(--font-size-2xl)"),
		fontWeight("var(--font-weight-semibold)"),
		textAlign("left"),
	)
	rule(".flip-back .set-h",
		justifyContent("space-between"),
	)
	rule(".flip-back .flip-title-balance",
		display("none"),
	)
	rule(".cf-overlay__body",
		padding("var(--space-5)"),
	)
	rule(".flip-back .set-body:not(.set-body-flush)",
		padding("var(--space-5)"),
	)
	rule(".cf-overlay__footer",
		padding("var(--space-4) var(--space-5)"),
	)
	rule(".cf-overlay__footer .btn-del, .flip-back .set-foot .btn-del",
		marginRight("auto"),
	)
	rule(".filter-inline-title",
		fontFamily("var(--font-sans)"),
		fontSize("var(--font-size-2xl)"),
		fontWeight("var(--font-weight-semibold)"),
		textAlign("left"),
	)
	rule(".filter-inline-panel.filter-sheet .filter-inline-body",
		padding("var(--space-5)"),
	)
	rule(".filter-inline-panel.filter-sheet .filter-sheet-clear",
		marginRight("auto"),
	)
	rule(".cf-overlay__footer button, .flip-back .set-btn",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".rvs [class*='rvs-'], .rvs [class*='rvw-']",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-regular)"),
		fontStyle("normal"),
		textTransform("none"),
	)
	rule(".rvs .rvs-big",
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".rvs .rvs-tier-count, .rvs .rvs-foot-sub, .rvs .rvs-note, .rvs .rvs-kbd, .rvs .rvw-rawpayee",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-regular)"),
		fontStyle("normal"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".rvs .rvs-kbd",
		textTransform("none"),
	)
	rule(".rvs .rvs-intro-title",
		fontFamily("var(--font-sans)"),
		fontSize("var(--font-size-2xl)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".txn-form-add .txt-picker:has(.txt-empty)",
		display("none"),
	)
}
