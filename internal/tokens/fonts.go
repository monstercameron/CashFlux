// SPDX-License-Identifier: MIT

package tokens

// Canonical typography tokens (3 families, 7 scale-aware sizes, 3 weights).
const (
	// Font families
	FontSans  = "var(--font-sans)"
	FontSerif = "var(--font-serif)"
	FontMono  = "var(--font-mono)"

	// Font sizes (all follow var(--ui-scale, 1))
	FontSizeXS   = "var(--font-size-xs)"
	FontSizeSM   = "var(--font-size-sm)"
	FontSizeMD   = "var(--font-size-md)"
	FontSizeLG   = "var(--font-size-lg)"
	FontSizeXL   = "var(--font-size-xl)"
	FontSize2XL  = "var(--font-size-2xl)"
	FontSizeHero = "var(--font-size-hero)"

	// Font weights
	FontWeightRegular  = "var(--font-weight-regular)"
	FontWeightMedium   = "var(--font-weight-medium)"
	FontWeightSemibold = "var(--font-weight-semibold)"
)

// FontRootEntries returns the canonical typography :root custom properties.
func FontRootEntries() []Entry {
	return []Entry{
		// Theme-overridable family inputs (internal/theme/theme.go writes --font-ui / --font-display).
		{Name: "--font-ui", Value: "Inter"},
		{Name: "--font-display", Value: "'Fraunces'"},

		// Families (3)
		{Name: "--font-sans", Value: `var(--font-ui, Inter), ui-sans-serif, system-ui, -apple-system, "Segoe UI", Roboto, sans-serif`},
		{Name: "--font-serif", Value: `var(--font-display, "Fraunces"), Georgia, serif`},
		{Name: "--font-mono", Value: `ui-monospace, SFMono-Regular, Menlo, Consolas, monospace`},

		// Sizes (7)
		{Name: "--font-size-xs", Value: "calc(12px * var(--ui-scale, 1))"},
		{Name: "--font-size-sm", Value: "calc(13px * var(--ui-scale, 1))"},
		{Name: "--font-size-md", Value: "calc(14px * var(--ui-scale, 1))"},
		{Name: "--font-size-lg", Value: "calc(16px * var(--ui-scale, 1))"},
		{Name: "--font-size-xl", Value: "calc(20px * var(--ui-scale, 1))"},
		{Name: "--font-size-2xl", Value: "calc(28px * var(--ui-scale, 1))"},
		{Name: "--font-size-hero", Value: "clamp(calc(28px * var(--ui-scale, 1)), 3vw, calc(36px * var(--ui-scale, 1)))"},

		// Weights (3)
		{Name: "--font-weight-regular", Value: "400"},
		{Name: "--font-weight-medium", Value: "500"},
		{Name: "--font-weight-semibold", Value: "600"},
	}
}
