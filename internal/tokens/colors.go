// SPDX-License-Identifier: MIT

package tokens

// Canonical semantic color tokens (surfaces, ink, borders, brand/status, overlays).
// Light/dark and custom themes override the underlying palette vars on :root.
const (
	// Surfaces
	ColorBg     = "var(--bg)"
	ColorBgCard = "var(--bg-card)"
	ColorBgElev = "var(--bg-elev)"
	ColorHover  = "var(--hover)"

	// Ink / text
	ColorText      = "var(--text)"
	ColorTextDim   = "var(--text-dim)"
	ColorTextFaint = "var(--text-faint)"
	ColorMuted     = "var(--muted)"

	// Borders
	ColorBorder         = "var(--border)"
	ColorBorderSubtle   = "var(--border-subtle)"
	ColorBorderStrong   = "var(--border-strong)"
	ColorBorderSelected = "var(--border-selected)"

	// Brand & semantic status
	ColorAccent    = "var(--accent)"
	ColorAccentDim = "var(--accent-dim)"
	ColorBrand     = "var(--brand)"
	ColorUp        = "var(--up)"
	ColorDown      = "var(--down)"
	ColorWarn      = "var(--warn)"
	ColorDanger    = "var(--danger)"

	// Neutral alpha tints & overlays (theme-adaptive via color-mix)
	ColorTintSubtle = "var(--tint-subtle)"
	ColorTintHover  = "var(--tint-hover)"
	ColorTintStrong = "var(--tint-strong)"
	ColorScrim      = "var(--scrim)"
)

// ColorRootEntries returns the theme-adaptive overlay and tint tokens.
// Core palette hues (--bg, --text, --accent, --border, etc.) remain owned by
// the theme blocks in rules_gen.go and internal/theme/theme.go.
func ColorRootEntries() []Entry {
	return []Entry{
		{Name: "--tint-subtle", Value: "color-mix(in srgb, var(--text) 4%, transparent)"},
		{Name: "--tint-hover", Value: "color-mix(in srgb, var(--text) 8%, transparent)"},
		{Name: "--tint-strong", Value: "color-mix(in srgb, var(--text) 14%, transparent)"},
		{Name: "--scrim", Value: "rgba(0, 0, 0, 0.56)"},
	}
}
