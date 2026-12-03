// SPDX-License-Identifier: MIT

package styles

import "github.com/monstercameron/CashFlux/internal/tokens"

// Package-local aliases to the shared internal/tokens font constants.
const (
	fontSans  = tokens.FontSans
	fontSerif = tokens.FontSerif
	fontMono  = tokens.FontMono

	fontSizeXS   = tokens.FontSizeXS
	fontSizeSM   = tokens.FontSizeSM
	fontSizeMD   = tokens.FontSizeMD
	fontSizeLG   = tokens.FontSizeLG
	fontSizeXL   = tokens.FontSizeXL
	fontSize2XL  = tokens.FontSize2XL
	fontSizeHero = tokens.FontSizeHero

	fontWeightRegular  = tokens.FontWeightRegular
	fontWeightMedium   = tokens.FontWeightMedium
	fontWeightSemibold = tokens.FontWeightSemibold
)

// registerFontTokens emits only the typography tokens (used by isolated unit tests).
func registerFontTokens() {
	entries := tokens.FontRootEntries()
	decls := make([]decl, 0, len(entries))
	for _, e := range entries {
		decls = append(decls, customProp(e.Name, e.Value))
	}
	rule(":root", decls...)
}
