// SPDX-License-Identifier: MIT

package styles

// registerV5Type applies the audited Transactions type scale and flattens the
// shared primary action. It runs after the page and component rules so the scale
// is the final authority for transaction controls.
func registerV5Type() {
	// The audit covers the transaction dialogs as well as the ledger. Keep these
	// overrides together so dialogs inherit the same four steps and three weights.
	rule(".flip-back .set-h h3",
		fontFamily("var(--font-sans)"),
		fontSize("var(--font-size-2xl)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".rvs, .rvs button, .rvs input, .rvs select, .rvs textarea, .rvs summary, .rvs p, .rvs span, .rvs [class*='rvw-'], .cf-overlay__surface--modal, .cf-overlay__surface--sheet, .txn-cal, .txn-cal *, .txn-edit .mtrend-spark-xaxis, .txn-edit .mtrend-spark-yaxis, .txn-edit .mtrend-spark-meta",
		fontFamily("var(--font-sans)"),
	)
	rule(".rvs button, .txn-form-add label, .txn-form-edit label",
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".rvs [class*='rvs-'], .rvs [class*='rvw-']",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-regular)"),
		fontStyle("normal"),
		textTransform("none"),
	)
	rule(".rvs .rvs-intro-title",
		fontFamily("var(--font-sans)"),
		fontSize("var(--font-size-2xl)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".rvs .rvs-big",
		fontSize("var(--font-size-xl)"),
		fontWeight("var(--font-weight-semibold)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".txn-form-add .labeled-field > div:first-child, .txn-form-edit .labeled-field > div:first-child, .txn-form-add .qa-sentence > label",
		fontWeight("var(--font-weight-medium)"),
	)
	rule(".rvs .rvs-tier-count, .rvs .rvs-foot-sub, .rvs .rvs-note, .rvs .rvs-kbd, .rvs .rvw-rawpayee, .txn-edit .mtrend-spark-xaxis, .txn-edit .mtrend-spark-yaxis, .txn-edit .mtrend-spark-meta, .txn-cal .txn-cal-ghost, .txn-cal .txn-cal-week-count",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-regular)"),
		fontStyle("normal"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".txn-cal .txn-cal-ghost-transfer, .txn-cal .txn-cal-transfer",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		fontStyle("normal"),
	)
	rule(".txn-cal .txn-cal-moved",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-regular)"),
		fontStyle("normal"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".txn-edit .mtrend-spark-xaxis, .txn-edit .mtrend-spark-yaxis",
		color("var(--muted)"),
	)
	rule(".empty[data-testid='txn-nomatch'] .btn-link",
		fontSize("var(--font-size-md)"),
		fontWeight("var(--font-weight-medium)"),
		fontStyle("normal"),
	)
	rule(".rvs .rvs-tier-count, .rvs .rvs-intro-count",
		fontVariantNumeric("tabular-nums"),
	)
	rule(".rvs .rvs-kbd",
		textTransform("none"),
		fontStyle("normal"),
	)
	rule(".bento-ledger .txn-table .td-cat, .bento-ledger .txn-table .td-acct",
		fontSize("var(--font-size-md)"),
	)
	rule(`.bento-ledger .txn-table button, .bento > .w[data-widget="txn-toolbar"] button`,
		fontSize("var(--font-size-md)"),
	)
	rule(".bento-ledger .txn-member-avatar, .bento-ledger .txn-table .td-user .cf-member-avatar, .bento-ledger .cf-member-avatar-stack .cf-member-avatar",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-semibold)"),
	)
	rule(".bento-ledger .txn-table .td-user, .notify-btn .notify-badge",
		fontSize("var(--font-size-xs)"),
		fontWeight("var(--font-weight-medium)"),
		fontVariantNumeric("tabular-nums"),
	)
	rule(".bento-ledger .txn-catsuggest + .txn-cat-choose",
		fontSize("var(--font-size-xs)"),
	)
	rule(".bento-ledger .txn-review-pill, .bento-ledger .txn-upcoming-badge",
		fontSize("var(--font-size-xs)"),
	)
	rule(".btn-primary",
		background("color-mix(in srgb, var(--accent) 72%, #000 28%)"),
		borderColor("color-mix(in srgb, var(--accent) 72%, #000 28%)"),
		color("#ffffff"),
		boxShadow("none"),
	)
}
