// SPDX-License-Identifier: MIT

// Package tokens is CashFlux's shared, platform-independent design token library.
// It is the single source of truth for CSS custom property names, default :root
// definitions, and typed Go var(--...) references across internal/styles,
// internal/ui/tw, internal/ui, internal/screens, internal/app, and internal/theme.
package tokens

// Entry pairs a CSS custom property name (e.g. "--space-2") with its default
// :root value (e.g. "8px").
type Entry struct {
	Name  string
	Value string
}

// RootEntries returns every canonical design token in deterministic cascade order
// for emission on :root by internal/styles.
func RootEntries() []Entry {
	out := make([]Entry, 0, 80)
	out = append(out, FontRootEntries()...)
	out = append(out, LayoutRootEntries()...)
	out = append(out, ColorRootEntries()...)
	out = append(out, ElevationRootEntries()...)
	out = append(out, MotionRootEntries()...)
	return out
}
