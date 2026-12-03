// SPDX-License-Identifier: MIT

package styles

// registerR6M keeps transaction row action labels accessible while simplifying
// the visible menu to a flat list with one divider before Delete.
func registerR6M() {
	rule(".txn-row-menu",
		display("contents"),
	)
	rule(".txn-row-menu .add-menu-section",
		display("none"),
	)
	rule(".txn-row-menu .add-menu-section:has(+ .add-item.danger)",
		display("block"),
		marginTop("var(--space-1)"),
		paddingTop("var(--space-2)"),
		borderTop("var(--border-hairline)"),
		height("0"),
		overflow("hidden"),
		lineHeight("0"),
	)
	rule(".txn-link-chooser",
		display("flex"),
		flexDirection("column"),
		gap("var(--space-2)"),
	)
	rule(".txn-link-chooser .btn",
		justifyContent("flex-start"),
		minHeight("2.5rem"),
	)
}
