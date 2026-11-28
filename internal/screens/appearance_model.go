// SPDX-License-Identifier: MIT

package screens

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/theme"
)

// appearanceThemeKey returns the i18n key for the active theme mode.
func appearanceThemeKey(t prefs.Theme) string {
	switch t {
	case prefs.ThemeLight:
		return "settings.themeLight"
	case prefs.ThemeSystem:
		return "settings.themeSystem"
	default:
		return "settings.themeDark"
	}
}

// appearanceMotionKey returns the i18n key for the active motion preference.
func appearanceMotionKey(m prefs.Motion) string {
	switch m {
	case prefs.MotionSubtle:
		return "settings.motionSubtle"
	case prefs.MotionOff:
		return "settings.motionOff"
	default:
		return "settings.motionFull"
	}
}

// appearanceDensityKey returns the i18n key for the active layout density.
func appearanceDensityKey(d theme.Density) string {
	if d == theme.Compact {
		return "settings.densityCompact"
	}
	return "settings.densityComfortable"
}

// appearanceThemeLabel returns the display name of the active theme preset,
// falling back to "Default" when unnamed.
func appearanceThemeLabel(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "Default"
	}
	return name
}

// appearanceFontShort extracts the primary family name from a CSS font stack
// (e.g. "ui-sans-serif, system-ui, sans-serif" → "System sans" via fallback or
// first family token) so the Pipeline summary stays concise.
func appearanceFontShort(font string) string {
	font = strings.TrimSpace(font)
	switch {
	case font == "":
		return "Inter"
	case strings.HasPrefix(font, "ui-sans-serif"):
		return "System sans"
	case strings.HasPrefix(font, "ui-serif"):
		return "System serif"
	case strings.HasPrefix(font, "ui-monospace"):
		return "Monospace"
	default:
		if i := strings.Index(font, ","); i > 0 {
			return strings.Trim(strings.TrimSpace(font[:i]), "\"'")
		}
		return strings.Trim(font, "\"'")
	}
}
