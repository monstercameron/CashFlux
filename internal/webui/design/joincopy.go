// SPDX-License-Identifier: MIT

package design

import (
	"maps"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

// JoinCopy puts the wording of the parts of a page together. A later part wins.
func JoinCopy(parts ...i18n.Catalog) i18n.Catalog {
	out := i18n.Catalog{Messages: map[string]string{}, Plurals: map[string]i18n.PluralForms{}}
	for _, part := range parts {
		maps.Copy(out.Messages, part.Messages)
		maps.Copy(out.Plurals, part.Plurals)
	}
	return out
}

// JoinTexts is JoinCopy for parts that are only messages, or only plurals.
func JoinTexts[V any](parts ...map[string]V) map[string]V {
	out := map[string]V{}
	for _, part := range parts {
		maps.Copy(out, part)
	}
	return out
}
