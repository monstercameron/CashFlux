// SPDX-License-Identifier: MIT

package styles

import "github.com/monstercameron/CashFlux/internal/tokens"

// registerDesignTokens emits every canonical design token from internal/tokens
// on :root. Called first in install.go so every rule and utility shares one
// authoritative source of truth.
func registerDesignTokens() {
	registerFontTokens()
	registerLayoutTokens()
	var decls []decl
	for _, e := range tokens.ColorRootEntries() {
		decls = append(decls, customProp(e.Name, e.Value))
	}
	for _, e := range tokens.ElevationRootEntries() {
		decls = append(decls, customProp(e.Name, e.Value))
	}
	for _, e := range tokens.MotionRootEntries() {
		decls = append(decls, customProp(e.Name, e.Value))
	}
	rule(":root", decls...)
}
