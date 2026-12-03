// SPDX-License-Identifier: MIT

package tokens

// Canonical elevation (shadows, focus ring, status rails) and z-index layer tokens.
const (
	// Shadows
	ShadowNone  = "none"
	ShadowSM    = "var(--shadow-1)"
	ShadowMD    = "var(--shadow-2)"
	ShadowLG    = "var(--shadow-3)"
	ShadowMenu  = "var(--shadow-menu)"
	ShadowFocus = "var(--shadow-focus)"

	// Status accent rails (left edge inset stripe)
	RailUp     = "var(--rail-up)"
	RailWarn   = "var(--rail-warn)"
	RailDanger = "var(--rail-danger)"
	RailAccent = "var(--rail-accent)"
	RailMuted  = "var(--rail-muted)"

	// Z-index layers
	ZBase      = "var(--z-base)"
	ZRaised    = "var(--z-raised)"
	ZSticky    = "var(--z-sticky)"
	ZLift      = "var(--z-lift)"
	ZCell      = "var(--z-cell)"
	ZDropdown  = "var(--z-dropdown)"
	ZRowMenu   = "var(--z-row-menu)"
	ZOverlay   = "var(--z-overlay)"
	ZRowActive = "var(--z-row-active)"
	ZPopover   = "var(--z-popover)"
	ZModal     = "var(--z-modal)"
	ZDialog    = "var(--z-dialog)"
	ZToast     = "var(--z-toast)"
	ZBanner    = "var(--z-banner)"
	ZLock      = "var(--z-lock)"
)

// ElevationRootEntries returns the canonical shadow, status-rail, and z-index :root tokens.
func ElevationRootEntries() []Entry {
	return []Entry{
		// Shadows
		{Name: "--shadow-1", Value: "0 1px 2px rgba(0, 0, 0, 0.22)"},
		{Name: "--shadow-2", Value: "0 8px 24px rgba(0, 0, 0, 0.28)"},
		{Name: "--shadow-3", Value: "0 20px 60px rgba(0, 0, 0, 0.38)"},
		{Name: "--shadow-menu", Value: "0 1px 2px rgba(0, 0, 0, 0.3), 0 12px 28px rgba(0, 0, 0, 0.45)"},
		{Name: "--shadow-focus", Value: "0 0 0 3px color-mix(in srgb, var(--accent) 22%, transparent)"},

		// Status accent rails
		{Name: "--rail-up", Value: "inset 4px 0 0 var(--up)"},
		{Name: "--rail-warn", Value: "inset 4px 0 0 var(--warn)"},
		{Name: "--rail-danger", Value: "inset 4px 0 0 var(--danger)"},
		{Name: "--rail-accent", Value: "inset 4px 0 0 var(--accent)"},
		{Name: "--rail-muted", Value: "inset 4px 0 0 var(--border)"},

		// Z-index layers
		{Name: "--z-base", Value: "0"},
		{Name: "--z-raised", Value: "5"},
		{Name: "--z-sticky", Value: "20"},
		{Name: "--z-lift", Value: "30"},
		{Name: "--z-cell", Value: "40"},
		{Name: "--z-dropdown", Value: "50"},
		{Name: "--z-row-menu", Value: "51"},
		{Name: "--z-overlay", Value: "60"},
		{Name: "--z-row-active", Value: "61"},
		{Name: "--z-popover", Value: "2000"},
		{Name: "--z-modal", Value: "3000"},
		{Name: "--z-dialog", Value: "3500"},
		{Name: "--z-toast", Value: "4000"},
		{Name: "--z-banner", Value: "9000"},
		{Name: "--z-lock", Value: "9500"},
	}
}
