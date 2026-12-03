// SPDX-License-Identifier: MIT

package styles

// registerBudgetsRecurringSurface emits the "Recurring in your budgets" tile
// (feedback #5): the committed-per-month header, the list of recurring rows with
// their frequency pill and amount, and the manage footer. Token-based so it
// tracks both themes. Registered from Register().
func registerBudgetsRecurringSurface() {
	rule(".brc-head",
		prop("display", "flex"),
		prop("align-items", "baseline"),
		prop("justify-content", "space-between"),
		prop("gap", "var(--space-3)"),
		prop("margin-bottom", "var(--space-1)"),
	)
	rule(".brc-total-label",
		prop("font-size", "var(--font-size-xs)"),
		prop("text-transform", "uppercase"),
		prop("letter-spacing", "0.03em"),
		prop("margin-right", "var(--space-2)"),
	)
	rule(".brc-total-val", prop("font-size", "var(--font-size-xl)"), prop("font-weight", "var(--font-weight-semibold)"))
	rule(".brc-count", prop("font-size", "var(--font-size-xs)"))

	rule(".brc-rows",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-2)"),
		prop("margin-top", "var(--space-3)"),
	)
	rule(".brc-row",
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-3)"),
		prop("padding", "var(--space-2) var(--space-3)"),
		prop("border", "var(--border-hairline)"),
		prop("border-radius", "var(--radius)"),
		prop("background", "var(--bg-card)"),
	)
	// Frequency pill — the point of the feature: how often, at a glance.
	rule(".brc-cadence",
		prop("flex", "0 0 auto"),
		prop("font-size", "var(--font-size-xs)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("letter-spacing", "0.02em"),
		prop("padding", "var(--space-1) var(--space-2)"),
		prop("border-radius", "var(--radius-pill)"),
		prop("background", "color-mix(in srgb, var(--accent) 12%, transparent)"),
		prop("color", "var(--accent)"),
		prop("white-space", "nowrap"),
		prop("min-width", "5.5rem"),
		prop("text-align", "center"),
	)
	rule(".brc-body", prop("flex", "1 1 auto"), prop("min-width", "0"))
	rule(".brc-label",
		prop("display", "block"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("color", "var(--text)"),
		prop("white-space", "nowrap"),
		prop("overflow", "hidden"),
		prop("text-overflow", "ellipsis"),
	)
	rule(".brc-meta", prop("margin-top", "var(--space-1)"))
	rule(".brc-amtcol",
		prop("flex", "0 0 auto"),
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("align-items", "flex-end"),
		prop("text-align", "right"),
	)
	rule(".brc-amt", prop("font-weight", "var(--font-weight-semibold)"), prop("color", "var(--text)"))
	rule(".brc-permo", prop("font-size", "var(--font-size-xs)"))
	rule(".brc-foot", prop("margin-top", "var(--space-3)"))
	rule(".brc-more", prop("padding", "var(--space-2) var(--space-3)"))

	// Future-period projection tile (#6): the in / out / net summary above the
	// projected-occurrence list.
	rule(".bfut-stats",
		prop("display", "flex"),
		prop("gap", "var(--space-5)"),
		prop("flex-wrap", "wrap"),
		prop("margin", "var(--space-3) 0 var(--space-1)"),
	)
	rule(".bfut-stat", prop("display", "flex"), prop("flex-direction", "column"))
	rule(".bfut-stat-label",
		prop("font-size", "var(--font-size-xs)"),
		prop("text-transform", "uppercase"),
		prop("letter-spacing", "0.03em"),
	)
	rule(".bfut-stat-val", prop("font-size", "var(--font-size-xl)"), prop("font-weight", "var(--font-weight-semibold)"))
}
