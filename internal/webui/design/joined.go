// SPDX-License-Identifier: MIT

package design

import (
	"regexp"
	"strings"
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
