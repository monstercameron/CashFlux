// SPDX-License-Identifier: MIT

//go:build js && wasm

package styles

// registerSmartSurface emits the bespoke /assistant Smart tab (and /smart route)
// surface — a from-scratch editorial layout, NOT the shared bento/tile/card kit:
// a masthead that leads with the findings count and the agent's voice, then the
// proven sections stacked as bespoke blocks whose legacy card chrome is dissolved
// so they read as editorial sections rather than stacked tiles. Registered after
// the generated rules so these win equal-specificity ties (and beat the
// !important .smart-card box via higher specificity).
func registerSmartSurface() {
	// ── The deck: stacked Settings-grade cards matching the rest of the suite. ──
	rule(".smt-deck",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("gap", "var(--space-4)"),
	)
	rule(".smt-fine",
		prop("font-size", "var(--font-size-xs)"),
		prop("color", "var(--text-dim)"),
		prop("margin", "var(--space-1) 0 0"),
	)
	rule(".smt-deck .smart-card[data-severity=\"alert\"]",
		prop("border-left-color", "var(--danger) !important"),
	)
	rule(".smt-deck .smart-card[data-severity=\"warn\"]",
		prop("border-left-color", "var(--warn) !important"),
	)
	rule(".smt-deck .smart-card[data-severity=\"nudge\"]",
		prop("border-left-color", "var(--accent) !important"),
	)
	rule(".smt-bulk-actions",
		prop("display", "flex"),
		prop("flex-wrap", "wrap"),
		prop("align-items", "center"),
		prop("gap", "var(--space-2)"),
	)
}
