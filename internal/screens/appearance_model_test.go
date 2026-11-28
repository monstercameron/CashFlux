// SPDX-License-Identifier: MIT

package screens

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/theme"
)

func TestAppearanceModelHelpers(t *testing.T) {
	if got := appearanceThemeKey(prefs.ThemeLight); got != "settings.themeLight" {
		t.Fatalf("light key = %q", got)
	}
	if got := appearanceThemeKey(prefs.ThemeSystem); got != "settings.themeSystem" {
		t.Fatalf("system key = %q", got)
	}
	if got := appearanceThemeKey(prefs.ThemeDark); got != "settings.themeDark" {
		t.Fatalf("dark key = %q", got)
	}

	if got := appearanceMotionKey(prefs.MotionOff); got != "settings.motionOff" {
		t.Fatalf("motion off key = %q", got)
	}
	if got := appearanceMotionKey(prefs.MotionSubtle); got != "settings.motionSubtle" {
		t.Fatalf("motion subtle key = %q", got)
	}
	if got := appearanceMotionKey(prefs.MotionFull); got != "settings.motionFull" {
		t.Fatalf("motion full key = %q", got)
	}

	if got := appearanceDensityKey(theme.Compact); got != "settings.densityCompact" {
		t.Fatalf("compact key = %q", got)
	}
	if got := appearanceDensityKey(theme.Comfortable); got != "settings.densityComfortable" {
		t.Fatalf("comfortable key = %q", got)
	}

	if got := appearanceThemeLabel(""); got != "Default" {
		t.Fatalf("blank theme label = %q, want Default", got)
	}
	if got := appearanceThemeLabel("  Forest  "); got != "Forest" {
		t.Fatalf("trimmed theme label = %q, want Forest", got)
	}

	fontCases := map[string]string{
		"":                                     "Inter",
		"Inter":                                "Inter",
		"ui-sans-serif, system-ui, sans-serif": "System sans",
		"ui-serif, Georgia, serif":             "System serif",
		"ui-monospace, SFMono-Regular, monospace": "Monospace",
		`"Plus Jakarta Sans", sans-serif`:         "Plus Jakarta Sans",
	}
	for in, want := range fontCases {
		if got := appearanceFontShort(in); got != want {
			t.Errorf("appearanceFontShort(%q) = %q, want %q", in, got, want)
		}
	}
}
