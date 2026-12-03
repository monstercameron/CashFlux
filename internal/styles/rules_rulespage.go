// SPDX-License-Identifier: MIT

package styles

// registerRulesSurface emits the /rules automation-ledger design: the auto-row
// bento host and the per-rule weight column (match count over a share bar of
// the heaviest rule). Hero/section/takeaway chrome reuses the shared
// rpt-*/debt-* rules so the page reads as a sibling of the Understand
// surfaces. Registered from Register().
func registerRulesSurface() {
	rule(".bento.bento-rules",
		prop("grid-template-rows", "auto"),
		prop("grid-auto-rows", "auto"),
	)
	rule(".bento.bento-rules > .w",
		prop("height", "auto"),
		prop("min-height", "0"),
		prop("overflow", "visible"),
	)
	rule(".bento.bento-rules > .w:has(.add-menu:not(.hidden-menu))",
		prop("z-index", "var(--z-lift)"),
	)
	// The rule's weight column: how many transactions its phrase catches.
	rule(".rule-figure",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("align-items", "flex-end"),
		prop("gap", "var(--space-1)"),
		prop("min-width", "8rem"),
		prop("flex-shrink", "0"),
	)
	rule(".rule-figure-n",
		prop("font-size", "var(--font-size-lg)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("font-variant-numeric", "tabular-nums"),
	)
	rule(".rule-figure-sub",
		prop("font-size", "var(--font-size-xs)"),
		prop("color", "var(--text-dim)"),
		prop("white-space", "nowrap"),
	)
	rule(".bento-rules .row-main .share-bar",
		prop("max-width", "24rem"),
	)
	// The match phrase is the rule's identity — give it the display voice.
	rule(".bento-rules .row-desc .rule-match",
		prop("font-weight", "var(--font-weight-semibold)"),
	)

	// The flip-modal editors' Save/Cancel bar sticks to the bottom of the
	// scrollable body, so a tall form (e.g. a rule with all three condition
	// slots open) never hides its actions below an unsignposted scroll.
	rule(".dataedit-actions",
		prop("position", "sticky"),
		prop("bottom", "0"),
		prop("display", "flex"),
		prop("gap", "var(--space-2)"),
		prop("padding", "var(--space-3) 0 var(--space-1)"),
		prop("margin-top", "var(--space-1)"),
		prop("background", "var(--bg-card)"),
		prop("border-top", "var(--border-hairline)"),
	)

	// Condition-slot headers: breathe between the checkbox and its label
	// (they rendered flush — "☐Condition 1").
	rule(".cond-slot-header",
		prop("display", "inline-flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-2)"),
	)

	// Block-level form rows span the whole grid. .form-grid is an auto-fit
	// column grid, so without this the conditions fieldset, the apply-existing
	// checkbox label, and the submit row each collapsed into a single ~150px
	// column BESIDE the fields on the wide /rules quick-add — helper paragraphs
	// rendered as 10ch-wide towers (task #1). Generic on purpose: any form-grid
	// row tagged fg-span is a full-width row (matches the .goal-add convention).
	rule(".form-grid > .fg-span",
		prop("grid-column", "1 / -1"),
	)
	// The conditions fieldset reads as a quiet sub-section, not a browser-default
	// bordered box; its legend takes the small set-label voice.
	rule(".cond-slots",
		prop("border", "0"),
		prop("padding", "0"),
		prop("margin", "var(--space-1) 0 0"),
		prop("min-width", "0"),
	)
	rule(".cond-slots > legend",
		prop("padding", "0"),
		prop("font-size", "var(--font-size-xs)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("color", "var(--text-dim)"),
		prop("margin-bottom", "var(--space-1)"),
	)
	rule(".cond-slots > .muted",
		prop("margin", "0 0 var(--space-2)"),
	)
	// Any SVG <text> inherits the app face (UI/UX task #33): third-party or
	// future chart code that emits SVG text would otherwise fall back to the
	// UA's 10px sans-serif (the review caught exactly that on v1.2.3 charts).
	// Presentation attributes lose to CSS, so this is a safe blanket.
	rule("#main svg text",
		prop("font-family", "inherit"),
	)

	// An enabled slot's editors sit in one tidy field/op/value row that wraps on
	// narrow widths instead of stacking full-width blocks.
	rule(".cond-slot-body",
		prop("display", "grid"),
		prop("grid-template-columns", "repeat(auto-fit, minmax(160px, 1fr))"),
		prop("gap", "var(--space-2)"),
		prop("margin", "var(--space-1) 0 var(--space-2) var(--space-5)"),
	)

	// ── Precedence chain: first-match-wins as a numbered spine. ─────────────
	rule(".rule-chain",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("margin-top", "var(--space-3)"),
		prop("border-left", "2px solid var(--border)"),
		prop("margin-left", "var(--space-4)"),
	)
	rule(".rule-chain-item",
		prop("display", "flex"),
		prop("align-items", "baseline"),
		prop("gap", "var(--space-4)"),
		prop("padding", "var(--space-2) 0 var(--space-2) var(--space-4)"),
		prop("position", "relative"),
	)
	// The precedence number sits ON the spine as an accent-ringed disc.
	rule(".rule-chain-n",
		prop("position", "absolute"),
		prop("left", "-0.85rem"),
		prop("top", "50%"),
		prop("transform", "translateY(-50%)"),
		prop("width", "1.7rem"),
		prop("height", "1.7rem"),
		prop("display", "inline-flex"),
		prop("align-items", "center"),
		prop("justify-content", "center"),
		prop("border-radius", "var(--radius-pill)"),
		prop("background", "var(--bg-card)"),
		prop("border", "1px solid var(--accent)"),
		prop("color", "var(--accent)"),
		prop("font-size", "var(--font-size-md)"),
		prop("font-weight", "var(--font-weight-semibold)"),
	)
	rule(".rule-chain-body",
		prop("display", "flex"),
		prop("flex-wrap", "wrap"),
		prop("align-items", "baseline"),
		prop("gap", "var(--space-1) var(--space-3)"),
		prop("padding-left", "var(--space-4)"),
	)
	rule(".rule-chain-match",
		prop("font-weight", "var(--font-weight-semibold)"),
	)
	rule(".rule-chain-cat",
		prop("color", "var(--text-dim)"),
		prop("font-size", "var(--font-size-md)"),
	)
	rule(".rule-chain-warn",
		prop("font-size", "var(--font-size-xs)"),
		prop("flex-basis", "100%"),
	)
	rule(".rule-chain-item.rule-chain-shadowed .rule-chain-match",
		prop("opacity", "0.55"),
		prop("text-decoration", "line-through"),
	)
	rule(".rule-chain-item.rule-chain-shadowed .rule-chain-n",
		prop("border-color", "var(--border)"),
		prop("color", "var(--text-dim)"),
	)
}
