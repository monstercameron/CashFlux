// SPDX-License-Identifier: MIT

package styles

// registerBV7G1 keeps the Edit budget effective-cap note readable beneath Limit.
func registerBV7G1() {
	rule(".budget-edit-effective-cap",
		fontSize("var(--font-size-xs)"),
		lineHeight("1.4"),
		margin("var(--space-1) 0 0"),
	)
}
