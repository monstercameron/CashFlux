// SPDX-License-Identifier: MIT

package styles

// registerCreditSurface emits the /credit bento-surface host rules. The tile
// internals reuse the shared hlt-* (factor tiles, formula block, variable
// chips) and credit-list/credit-item rules, so only the grid host is new.
func registerCreditSurface() {
	rule(".bento.bento-credit",
		prop("grid-template-rows", "auto"),
		prop("grid-auto-rows", "auto"),
	)
	rule(".bento.bento-credit > .w",
		prop("height", "auto"),
		prop("min-height", "0"),
		prop("overflow", "visible"),
	)
	// The not-a-FICO line carries chip weight (bordered, iconed) instead of
	// reading as the dimmest filler text in the hero.
	rule(".crd-disclaimer",
		prop("display", "inline-flex"),
		prop("align-items", "center"),
		prop("gap", "var(--space-2)"),
		prop("padding", "var(--space-1) var(--space-3)"),
		prop("border", "var(--border-dashed)"),
		prop("border-radius", "var(--radius-pill)"),
		prop("font-size", "var(--font-size-xs)"),
		prop("color", "var(--text-dim)"),
		prop("opacity", "0.85"),
		prop("max-width", "34rem"),
	)
	// The aggregate meter carries a tick at the 30% target so value-vs-target is
	// visual, not just prose.
	rule(".crd-meter-wrap",
		prop("position", "relative"),
	)
	rule(".crd-target-tick",
		prop("position", "absolute"),
		prop("left", "30%"),
		prop("top", "-3px"),
		prop("bottom", "-3px"),
		prop("width", "2px"),
		prop("background", "var(--text)"),
		prop("opacity", "0.55"),
		prop("border-radius", "var(--radius-sm)"),
		prop("pointer-events", "none"),
	)
}
