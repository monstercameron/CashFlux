// SPDX-License-Identifier: MIT

package tokens

// Canonical spacing, border-radius, and border shorthand tokens.
const (
	// Spacing scale (strict 4px grid)
	Space0 = "var(--space-0)" // 0
	Space1 = "var(--space-1)" // 4px
	Space2 = "var(--space-2)" // 8px
	Space3 = "var(--space-3)" // 12px
	Space4 = "var(--space-4)" // 16px
	Space5 = "var(--space-5)" // 24px
	Space6 = "var(--space-6)" // 32px
	Space7 = "var(--space-7)" // 48px
	Space8 = "var(--space-8)" // 64px

	// Semantic spacing aliases
	GapInline  = "var(--gap-inline)"  // 8px
	GapStack   = "var(--gap-stack)"   // 12px
	GapSection = "var(--gap-section)" // 16px
	GapPanel   = "var(--gap-panel)"   // 16px
	GapItem    = "var(--gap-item)"    // 12px
	PadControl = "var(--pad-control)" // 8px 12px
	PadCard    = "var(--pad-card)"    // 16px
	PadModal   = "var(--pad-modal)"   // 24px

	// Border radii (5 steps + theme --radius)
	Radius0    = "var(--radius-0)"    // 0
	RadiusSM   = "var(--radius-sm)"   // 4px
	RadiusMD   = "var(--radius-md)"   // 8px
	RadiusLG   = "var(--radius-lg)"   // 12px
	RadiusPill = "var(--radius-pill)" // 999px
	Radius     = "var(--radius)"      // custom-theme corner-radius knob

	// Standard borders (4 shorthands)
	BorderHairline = "var(--border-hairline)"    // 1px solid var(--border)
	BorderSubtle   = "var(--border-subtle-line)" // 1px solid var(--border-subtle)
	BorderStrong   = "var(--border-strong-line)" // 1px solid var(--border-strong)
	BorderDashed   = "var(--border-dashed)"      // 1px dashed var(--border)
)

// LayoutRootEntries returns the canonical spacing, radius, and border :root custom properties.
func LayoutRootEntries() []Entry {
	return []Entry{
		// Spacing scale (4px grid)
		{Name: "--space-0", Value: "0"},
		{Name: "--space-1", Value: "4px"},
		{Name: "--space-2", Value: "8px"},
		{Name: "--space-3", Value: "12px"},
		{Name: "--space-4", Value: "16px"},
		{Name: "--space-5", Value: "24px"},
		{Name: "--space-6", Value: "32px"},
		{Name: "--space-7", Value: "48px"},
		{Name: "--space-8", Value: "64px"},

		// Semantic spacing aliases
		{Name: "--gap-inline", Value: "var(--space-2)"},
		{Name: "--gap-stack", Value: "var(--space-3)"},
		{Name: "--gap-section", Value: "var(--space-4)"},
		{Name: "--gap-panel", Value: "var(--space-4)"},
		{Name: "--gap-item", Value: "var(--space-3)"},
		{Name: "--pad-control", Value: "var(--space-2) var(--space-3)"},
		{Name: "--pad-card", Value: "var(--space-4)"},
		{Name: "--pad-modal", Value: "var(--space-5)"},
		{Name: "--tray-pad", Value: "var(--space-3)"},

		// Border radii
		{Name: "--radius-0", Value: "0"},
		{Name: "--radius-sm", Value: "4px"},
		{Name: "--radius-md", Value: "8px"},
		{Name: "--radius-lg", Value: "12px"},
		{Name: "--radius-pill", Value: "999px"},
		{Name: "--tray-radius", Value: "var(--radius-lg)"},

		// Standard borders
		{Name: "--border-hairline", Value: "1px solid var(--border)"},
		{Name: "--border-subtle-line", Value: "1px solid var(--border-subtle)"},
		{Name: "--border-strong-line", Value: "1px solid var(--border-strong)"},
		{Name: "--border-dashed", Value: "1px dashed var(--border)"},
	}
}
