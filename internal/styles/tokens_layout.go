// SPDX-License-Identifier: MIT

package styles

// Canonical layout, spacing, border-radius, and border tokens — the single
// source of truth across CashFlux (enforced by layout_tokens_test.go in
// internal/styles and internal/screenlint).
const (
	// Spacing scale (strict 4px grid, 9 steps)
	space0 = "var(--space-0)" // 0
	space1 = "var(--space-1)" // 4px
	space2 = "var(--space-2)" // 8px
	space3 = "var(--space-3)" // 12px
	space4 = "var(--space-4)" // 16px
	space5 = "var(--space-5)" // 24px
	space6 = "var(--space-6)" // 32px
	space7 = "var(--space-7)" // 48px
	space8 = "var(--space-8)" // 64px

	// Semantic spacing aliases
	gapInline  = "var(--gap-inline)"  // 8px
	gapStack   = "var(--gap-stack)"   // 12px
	gapSection = "var(--gap-section)" // 16px
	padControl = "var(--pad-control)" // 8px 12px
	padCard    = "var(--pad-card)"    // 16px
	padModal   = "var(--pad-modal)"   // 24px

	// Border radii (5 steps + theme --radius)
	radius0    = "var(--radius-0)"    // 0
	radiusSM   = "var(--radius-sm)"   // 4px
	radiusMD   = "var(--radius-md)"   // 8px
	radiusLG   = "var(--radius-lg)"   // 12px
	radiusPill = "var(--radius-pill)" // 999px

	// Canonical borders (4 shorthands)
	borderHairline = "var(--border-hairline)" // 1px solid var(--border)
	borderSubtle   = "var(--border-subtle-line)"
	borderStrong   = "var(--border-strong-line)"
	borderDashed   = "var(--border-dashed)"
)

// registerLayoutTokens emits the canonical spacing, radius, and border custom
// properties on :root. Registered right after registerFontTokens() in install.go.
func registerLayoutTokens() {
	rule(":root",
		// Spacing scale (strict 4px grid)
		customProp("--space-0", "0"),
		customProp("--space-1", "4px"),
		customProp("--space-2", "8px"),
		customProp("--space-3", "12px"),
		customProp("--space-4", "16px"),
		customProp("--space-5", "24px"),
		customProp("--space-6", "32px"),
		customProp("--space-7", "48px"),
		customProp("--space-8", "64px"),

		// Semantic spacing aliases
		customProp("--gap-inline", "var(--space-2)"),
		customProp("--gap-stack", "var(--space-3)"),
		customProp("--gap-section", "var(--space-4)"),
		customProp("--gap-panel", "var(--space-4)"),
		customProp("--gap-item", "var(--space-3)"),
		customProp("--pad-control", "var(--space-2) var(--space-3)"),
		customProp("--pad-card", "var(--space-4)"),
		customProp("--pad-modal", "var(--space-5)"),
		customProp("--tray-pad", "var(--space-3)"),

		// Border radii (5 steps; --radius stays the custom-theme knob in rules_gen.go)
		customProp("--radius-0", "0"),
		customProp("--radius-sm", "4px"),
		customProp("--radius-md", "8px"),
		customProp("--radius-lg", "12px"),
		customProp("--radius-pill", "999px"),
		customProp("--tray-radius", "var(--radius-lg)"),

		// Canonical borders
		customProp("--border-hairline", "1px solid var(--border)"),
		customProp("--border-subtle-line", "1px solid var(--border-subtle)"),
		customProp("--border-strong-line", "1px solid var(--border-strong)"),
		customProp("--border-dashed", "1px dashed var(--border)"),
	)
}
