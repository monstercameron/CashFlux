// SPDX-License-Identifier: MIT

package styles

// registerAccountsS3 holds the Accounts rules for the sweep cards, the sweep-rules form and the
// reconcile panel. The shared Callout, KeyValue, Field and EntityRow components bring their own
// look; these rules only place them.
func registerAccountsS3() {
	// A sweep proposal: the live callout with its approve and dismiss buttons beneath it.
	rule(".acct-sweep-card",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".acct-sweep-card .callout-body p",
		margin("0"),
	)
	rule(".acct-sweep-actions",
		display("flex"),
		flexWrap("wrap"),
		alignItems("center"),
		gap("var(--space-2)"),
	)

	// A row that sits inside a wrapper element for its test id. The wrapper makes every row a
	// first child, so the divider that .row:first-child removes comes back for the second row on.
	rule(".acct-s3-item + .acct-s3-item > .row",
		borderTop("var(--border-hairline)"),
	)

	// Field labels in the sweep-rules form and the reconcile header read as quiet captions, the
	// look the stacked labels had before they moved to the shared Field.
	rule(".sweep-add .cf-field-label, .reconcile-header .cf-field-label",
		fontSize("var(--font-size-xs)"),
		lineHeight("1.3"),
		color("var(--text-dim)"),
	)
	rule(".reconcile-header .cf-field",
		marginTop("var(--space-2)"),
	)

	// The reconcile worksheet: the closing line of the sum carries the weight.
	rule(".kv-value.acct-ws-total",
		fontWeight("var(--font-weight-semibold)"),
	)

	// A history row's forced-reconciliation tag sits left of the statement balance.
	rule(".acct-recon-forced",
		marginRight("var(--space-3)"),
	)
}
