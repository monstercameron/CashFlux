// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"strings"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/theme"
)

const themeStoreID = theme.ThemeKey

// CurrentAccent returns the active theme's accent from the --accent custom property
// written on the document root — the single source of truth for the accent, whichever
// system (the theme engine's ApplyTheme or the legacy prefs swatch) last wrote it. Both
// set it as an INLINE style, so we read the inline declaration directly rather than via
// getComputedStyle: reading the computed style forces a synchronous reflow, and doing that
// on every chart render noticeably slowed re-renders (it delayed unrelated re-render-driven
// DOM updates past their expected window). Charts rendered through the D3 layer paint the
// color into SVG stroke/fill attributes (where CSS var() can't resolve), so they need this
// resolved value. Falls back to the default seagreen when unset or the DOM is unavailable.
func CurrentAccent() string {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		return "#2e8b57"
	}
	root := doc.Get("documentElement")
	if !root.Truthy() {
		return "#2e8b57"
	}
	style := root.Get("style")
	if !style.Truthy() || style.Get("getPropertyValue").Type() != js.TypeFunction {
		return "#2e8b57"
	}
	if v := strings.TrimSpace(style.Call("getPropertyValue", "--accent").String()); v != "" {
		return v
	}
	return "#2e8b57"
}

// LoadTheme returns the active appearance theme. If the user has saved a custom
// theme it is loaded from localStorage; otherwise the theme is migrated from the
// legacy display preferences (theme.FromPrefs) so a fresh install reproduces the
// app's default appearance exactly. A "system" preference is resolved to a
// concrete light/dark palette here, where the OS color scheme is readable.
func LoadTheme() theme.Theme {
	if raw := SettingKVGet(themeStoreID); raw != "" {
		if t, err := theme.FromJSON([]byte(raw)); err == nil {
			return t
		}
	}
	return DefaultTheme()
}

// DefaultTheme returns the theme migrated from the current display preferences,
// ignoring any saved custom theme — the target of the editor's "reset to
// default". A "system" preference is resolved to a concrete light/dark palette.
func DefaultTheme() theme.Theme {
	p := loadPrefs()
	p.Theme = resolvePrefsTheme(p.Theme)
	return theme.FromPrefs(p)
}

// HasCustomTheme reports whether a user-saved theme is pinned in storage.
// With one, LoadTheme returns it verbatim; without, the theme is re-derived
// from the display preferences and so follows the mode toggle by itself.
func HasCustomTheme() bool { return SettingKVGet(themeStoreID) != "" }

// ClearTheme removes the saved custom theme, returning appearance control to
// the live prefs-derived default. This is what "reset to default" must do:
// persisting a default-shaped SNAPSHOT instead would keep pinning the shell
// to the mode current at reset time, leaving the Mode control writing a
// preference nothing reads.
func ClearTheme() { SettingKVDelete(themeStoreID) }

// SaveThemeSelection mirrors theme edits into preferences via theme.ApplyToPrefs,
// persists them first, and then applies and stores the theme.
func SaveThemeSelection(prev, next theme.Theme) error {
	p := theme.ApplyToPrefs(loadPrefs(), prev, next)
	if err := PersistPrefs(p); err != nil {
		return err
	}
	if prefsCaptured {
		capturedPrefs.Set(p)
	}
	ApplyTheme(next)
	PersistTheme(next)
	return nil
}

// ResetTheme resets the mirrored appearance preferences via theme.ResetPrefs,
// removes any saved custom theme, and applies and returns the default theme.
func ResetTheme() (theme.Theme, error) {
	p := theme.ResetPrefs(loadPrefs())
	if err := SetPrefs(p); err != nil {
		return theme.Theme{}, err
	}
	ClearTheme()
	def := DefaultTheme()
	ApplyTheme(def)
	return def, nil
}

// SyncThemeToMode re-bases a saved custom theme whose shell disagrees with
// the (resolved) mode preference: the surface palette swaps to the target
// mode's stock palette while the personal tokens — accent, fonts, radius,
// scale, density, icon stroke — ride along. Without this, a mode flip
// silently loses to the saved theme (ApplyTheme derives data-theme from the
// THEME's luminance), so the readouts would claim Light over a still-dark
// app. No-op when no theme is saved or the saved theme already matches.
func SyncThemeToMode(p prefs.Prefs) {
	if !HasCustomTheme() {
		return
	}
	t := LoadTheme()
	p.Theme = resolvePrefsTheme(p.Theme)
	if t.IsLight() == (p.Theme == prefs.ThemeLight) {
		return
	}
	nb := theme.FromPrefs(p)
	nb.Name = "Custom"
	nb.Accent = t.Accent
	nb.Radius = t.Radius
	nb.FontUI = t.FontUI
	nb.FontDisplay = t.FontDisplay
	nb.Scale = t.Scale
	nb.Density = t.Density
	nb.IconStroke = t.IconStroke
	PersistTheme(nb)
}

// PersistTheme saves the active theme to localStorage so it survives reloads.
func PersistTheme(t theme.Theme) {
	data, err := t.ToJSON()
	if err != nil {
		return
	}
	SettingKVSet(themeStoreID, string(data))
}

// ApplyTheme reflects a theme's design tokens onto the document root as CSS
// custom properties, so the stylesheet repaints to match. It writes every var
// from CSSVars() plus a --bg alias (the legacy stylesheet paints the app
// background from --bg, while the engine names it --bg-base), so editing the
// background actually takes effect. Call it on boot and whenever the theme
// changes. With the migrated default theme every value equals the stylesheet's
// own default, so the first application is a no-op the user can't see.
func ApplyTheme(t theme.Theme) {
	root := js.Global().Get("document").Get("documentElement")
	if root.IsNull() || root.IsUndefined() {
		return
	}
	style := root.Get("style")
	vars := t.CSSVars()
	for k, v := range vars {
		style.Call("setProperty", k, v)
	}
	style.Call("setProperty", "--bg", vars["--bg-base"])
	// The theme owns density: the stylesheet keys compact spacing off the
	// data-density attribute, and --ui-scale (set above via CSSVars) drives the
	// zoom. This makes the theme the single source of truth for both (the legacy
	// prefs no longer apply them).
	root.Call("setAttribute", "data-density", vars["--density"])

	// The theme also owns the shell skin (C69). The hand-written
	// [data-theme="light"] stylesheet override re-skins the rail / header / bento,
	// but it only fires off the data-theme attribute — which the engine never set,
	// so a light preset (Paper) painted light cards inside a still-dark shell.
	// Derive data-theme from the theme's own luminance so any light theme lights the
	// shell. Boot applies the theme after prefs (app.go), making this the
	// authoritative writer, and the migrated default theme matches the prefs value
	// so nothing flips for existing dark/light users.
	shell := "dark"
	if t.IsLight() {
		shell = "light"
	}
	root.Call("setAttribute", "data-theme", shell)
}

// resolvePrefsTheme collapses the "system" theme preference to a concrete
// light or dark value by consulting the OS color scheme, so a migrated theme
// has fixed surfaces. Concrete preferences pass through unchanged.
func resolvePrefsTheme(t prefs.Theme) prefs.Theme {
	if t != prefs.ThemeSystem {
		return t
	}
	m := js.Global().Call("matchMedia", "(prefers-color-scheme: light)")
	if !m.IsNull() && !m.IsUndefined() && m.Get("matches").Bool() {
		return prefs.ThemeLight
	}
	return prefs.ThemeDark
}
