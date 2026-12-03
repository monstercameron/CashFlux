// SPDX-License-Identifier: MIT

package styles

import "github.com/monstercameron/CashFlux/internal/tokens"

// Package-local aliases to the shared internal/tokens layout constants.
const (
	space0 = tokens.Space0
	space1 = tokens.Space1
	space2 = tokens.Space2
	space3 = tokens.Space3
	space4 = tokens.Space4
	space5 = tokens.Space5
	space6 = tokens.Space6
	space7 = tokens.Space7
	space8 = tokens.Space8

	gapInline  = tokens.GapInline
	gapStack   = tokens.GapStack
	gapSection = tokens.GapSection
	padControl = tokens.PadControl
	padCard    = tokens.PadCard
	padModal   = tokens.PadModal

	radius0    = tokens.Radius0
	radiusSM   = tokens.RadiusSM
	radiusMD   = tokens.RadiusMD
	radiusLG   = tokens.RadiusLG
	radiusPill = tokens.RadiusPill

	borderHairline = tokens.BorderHairline
	borderSubtle   = tokens.BorderSubtle
	borderStrong   = tokens.BorderStrong
	borderDashed   = tokens.BorderDashed
)

// registerLayoutTokens emits only the layout tokens (used by isolated unit tests).
func registerLayoutTokens() {
	entries := tokens.LayoutRootEntries()
	decls := make([]decl, 0, len(entries))
	for _, e := range entries {
		decls = append(decls, customProp(e.Name, e.Value))
	}
	rule(":root", decls...)
}
