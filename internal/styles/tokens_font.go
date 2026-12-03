// SPDX-License-Identifier: MIT

package styles

// Canonical font tokens — the single source of truth for typography across CashFlux.
// Every font-family, font-size, and font-weight declaration in internal/styles,
// internal/screens, internal/app, and internal/ui must reference one of these
// tokens (enforced by font_tokens_test.go in internal/styles and internal/screenlint).
//
// Custom user themes (internal/theme/theme.go) still override --font-ui and
// --font-display; --font-sans and --font-serif read them automatically.
const (
	// Families (3)
	fontSans  = "var(--font-sans)"
	fontSerif = "var(--font-serif)"
	fontMono  = "var(--font-mono)"

	// Sizes (7 — all follow var(--ui-scale, 1))
	fontSizeXS   = "var(--font-size-xs)"
	fontSizeSM   = "var(--font-size-sm)"
	fontSizeMD   = "var(--font-size-md)"
	fontSizeLG   = "var(--font-size-lg)"
	fontSizeXL   = "var(--font-size-xl)"
	fontSize2XL  = "var(--font-size-2xl)"
	fontSizeHero = "var(--font-size-hero)"

	// Weights (3)
	fontWeightRegular  = "var(--font-weight-regular)"
	fontWeightMedium   = "var(--font-weight-medium)"
	fontWeightSemibold = "var(--font-weight-semibold)"
)

// registerFontTokens emits the canonical typography custom properties on :root.
// Registered first in install.go so every rule and utility can rely on them.
func registerFontTokens() {
	rule(":root",
		// Theme-overridable base family inputs (custom themes write --font-ui / --font-display).
		customProp("--font-ui", "Inter"),
		customProp("--font-display", "'Fraunces'"),

		// Canonical font families (3)
		customProp("--font-sans", `var(--font-ui, Inter), ui-sans-serif, system-ui, -apple-system, "Segoe UI", Roboto, sans-serif`),
		customProp("--font-serif", `var(--font-display, "Fraunces"), Georgia, serif`),
		customProp("--font-mono", `ui-monospace, SFMono-Regular, Menlo, Consolas, monospace`),

		// Canonical font sizes (7)
		customProp("--font-size-xs", "calc(12px * var(--ui-scale, 1))"),
		customProp("--font-size-sm", "calc(13px * var(--ui-scale, 1))"),
		customProp("--font-size-md", "calc(14px * var(--ui-scale, 1))"),
		customProp("--font-size-lg", "calc(16px * var(--ui-scale, 1))"),
		customProp("--font-size-xl", "calc(20px * var(--ui-scale, 1))"),
		customProp("--font-size-2xl", "calc(28px * var(--ui-scale, 1))"),
		customProp("--font-size-hero", "clamp(calc(28px * var(--ui-scale, 1)), 3vw, calc(36px * var(--ui-scale, 1)))"),

		// Canonical font weights (3)
		customProp("--font-weight-regular", "400"),
		customProp("--font-weight-medium", "500"),
		customProp("--font-weight-semibold", "600"),
	)
}
