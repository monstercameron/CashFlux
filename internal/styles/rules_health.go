// SPDX-License-Identifier: MIT

package styles

// registerHealthSurface emits the /health bento-surface design: the host grid,
// the factor-tile value/variable-chip chrome, and the formula-identity block.
// Section/hero/takeaway chrome reuses the shared debt-*/rpt-* rules; everything
// is token-based so it tracks every theme. Registered from Register().
func registerHealthSurface() {
	rule(".bento.bento-health",
		prop("grid-template-rows", "auto"),
		prop("grid-auto-rows", "auto"),
	)
	rule(".bento.bento-health > .w",
		prop("height", "auto"),
		prop("min-height", "0"),
		prop("overflow", "visible"),
	)
	// Focus-next step rows: buttons stretch + center their text by default inside
	// the tile — pin the step copy left so the list reads as rows.
	rule(".bento-health .row",
		prop("align-items", "flex-start"),
		prop("text-align", "left"),
	)
	// Factor tile: the current value vs its target on one line above the meter.
	rule(".hlt-factor-head",
		prop("display", "flex"),
		prop("align-items", "baseline"),
		prop("justify-content", "space-between"),
		prop("gap", "var(--space-3)"),
		prop("margin-bottom", "var(--space-2)"),
	)
	rule(".hlt-factor-value",
		prop("font-size", "var(--font-size-2xl)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("line-height", "1.05"),
		prop("font-variant-numeric", "tabular-nums"),
	)
	// The factor's live engine-variable identity chip.
	rule(".hlt-varchip",
		prop("display", "inline-flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-1)"),
		prop("margin-top", "var(--space-3)"),
		prop("padding", "var(--space-1) var(--space-2)"),
		prop("border", "var(--border-hairline)"),
		prop("border-radius", "var(--radius-pill)"),
		prop("font-size", "var(--font-size-xs)"),
		prop("background", "color-mix(in srgb, var(--accent) 7%, transparent)"),
	)
	rule(".hlt-varchip code",
		prop("font-family", "var(--font-mono)"),
		prop("color", "var(--accent)"),
	)
	// Factor footer: the variable chip left, the act CTA right.
	rule(".hlt-factor-foot",
		prop("display", "flex"),
		prop("align-items", "center"),
		prop("justify-content", "space-between"),
		prop("gap", "var(--space-3)"),
		prop("margin-top", "var(--space-3)"),
	)
	rule(".hlt-factor-foot .hlt-varchip",
		prop("margin-top", "0"),
	)
	// The per-factor scoring-curve disclosure.
	rule(".hlt-curve > summary",
		prop("cursor", "pointer"),
		prop("font-size", "var(--font-size-xs)"),
		prop("opacity", "0.7"),
		prop("margin-top", "var(--space-2)"),
	)
	// Composition / Scoring / Example blocks inside the disclosure, each with a small
	// uppercase label.
	rule(".hlt-detail",
		prop("margin-top", "var(--space-3)"),
	)
	rule(".hlt-detail-label",
		prop("display", "block"),
		prop("font-size", "var(--font-size-xs)"),
		prop("font-weight", "var(--font-weight-semibold)"),
		prop("letter-spacing", "0.05em"),
		prop("text-transform", "uppercase"),
		prop("color", "var(--text-faint)"),
		prop("margin-bottom", "var(--space-1)"),
	)
	// The factor's composition equation (variable = molecule / atoms).
	rule(".hlt-eq",
		prop("display", "block"),
		prop("font-family", "var(--font-mono)"),
		prop("font-size", "var(--font-size-xs)"),
		prop("line-height", "1.5"),
		prop("color", "var(--text)"),
		prop("background", "color-mix(in srgb, var(--accent) 6%, var(--bg-elev))"),
		prop("border", "var(--border-hairline)"),
		prop("border-radius", "var(--radius-md)"),
		prop("padding", "var(--space-2) var(--space-2)"),
		prop("margin-top", "var(--space-1)"),
		prop("overflow-x", "auto"),
		prop("white-space", "pre-wrap"),
		prop("overflow-wrap", "anywhere"),
	)
	rule(".hlt-eq-note",
		prop("display", "block"),
		prop("font-size", "var(--font-size-xs)"),
		prop("margin-top", "var(--space-1)"),
	)
	rule(".hlt-formula > summary",
		prop("cursor", "pointer"),
	)
	// The score's formula identity under the hero ring.
	rule(".hlt-formula",
		prop("margin-top", "var(--space-4)"),
		prop("padding-top", "var(--space-4)"),
		prop("border-top", "var(--border-dashed)"),
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-2)"),
	)
	rule(".hlt-formula-code",
		prop("display", "block"),
		prop("font-family", "var(--font-mono)"),
		prop("font-size", "var(--font-size-xs)"),
		prop("line-height", "1.55"),
		prop("color", "var(--accent)"),
		prop("background", "var(--bg-elev)"),
		prop("border", "var(--border-hairline)"),
		prop("border-radius", "var(--radius-lg)"),
		prop("padding", "var(--space-2) var(--space-3)"),
		prop("overflow-x", "auto"),
		prop("white-space", "pre-wrap"),
		prop("word-break", "break-word"),
	)
}
