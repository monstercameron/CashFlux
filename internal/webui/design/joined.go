// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"regexp"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

// soundsLikeI finds a name that begins with the sound of a Spanish "i": Internet, Impuestos, Hipoteca. Hielo and
// iones begin with that of a consonant, and an iPhone with that of "ai".
var soundsLikeI = regexp.MustCompile(`^(?:[Hh][IiÍí]|[IÍí]|i[^A-Z])`)

var soundsLikeY = regexp.MustCompile(`^(?i:h?i[aeouáéóú])`)

// Joined is a sentence that ends a list of names with last. In Spanish the word before it is "e" and not "y" when
// both would sound the same: "Casa y Comida", but "Casa e Internet".
func Joined(sentence, last string) string {
	if Language() != "es" || !soundsLikeI.MatchString(last) || soundsLikeY.MatchString(last) {
		return sentence
	}
	return strings.Replace(sentence, " y "+last, " e "+last, 1)
}

// Listed writes several names in a sentence: "EUR, MXN and THB". They may be in any script.
func Listed(ctx context.Context, names []string) string {
	own := make([]string, len(names))
	for i, name := range names {
		own[i] = Isolated(name)
	}
	if len(own) < 2 {
		return strings.Join(own, "")
	}
	last := len(own) - 1
	return Joined(i18n.T(ctx, "web.list.and", i18n.Str("some", strings.Join(own[:last], i18n.T(ctx, "web.list.sep"))), i18n.Str("last", own[last])), own[last])
}
