// SPDX-License-Identifier: MIT

package styles

func registerFUT2() {
	rule(".txn-future-empty-line",
		prop("margin", "var(--space-2) 0"),
		prop("font-style", "normal"),
		prop("color", "var(--text)"),
	)
	rule(".txn-scheduled-ghost",
		prop("display", "grid"),
		prop("grid-template-columns", "7rem minmax(12rem,1fr) 10rem 10rem 7rem 7rem"),
		prop("align-items", "center"),
		prop("gap", "var(--space-2)"),
		prop("padding", "var(--space-2) var(--space-3)"),
		prop("border-bottom", "var(--border-hairline)"),
		prop("color", "var(--text)"),
		prop("font-style", "normal"),
		prop("opacity", "1"),
	)
	rule(".txn-scheduled-ghost .td-acct",
		prop("min-width", "0"),
		prop("overflow", "hidden"),
		prop("text-overflow", "ellipsis"),
		prop("white-space", "nowrap"),
	)
	rule(".txn-scheduled-name",
		prop("min-width", "0"),
		prop("overflow", "hidden"),
		prop("text-overflow", "ellipsis"),
		prop("white-space", "nowrap"),
	)
	rule(".txn-scheduled-pill",
		prop("display", "inline-flex"),
		prop("align-items", "center"),
		prop("padding", "var(--space-1) var(--space-2)"),
		prop("border", "var(--border-dashed)"),
		prop("border-radius", "var(--radius-pill)"),
		prop("color", "var(--text)"),
		prop("font-size", "var(--font-size-xs)"),
	)
	rule(".txn-scheduled-menu",
		prop("position", "relative"),
		prop("display", "flex"),
		prop("justify-content", "center"),
	)
}
