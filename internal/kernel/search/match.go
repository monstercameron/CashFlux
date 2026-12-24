// SPDX-License-Identifier: MIT

package search

import "strings"

// Match reports whether a query fits a name, or the other words for the same thing. Every word of the
// query has to be there, in any order: anywhere in the name, or as the beginning of one of the other
// words. So "check" finds "Paycheck", but not all that is also called a paycheck. Capitals and accents do
// not matter: "cafe" finds "Café". A query without words fits everything.
func Match(name, others, query string) bool {
	name = fold(name)
	begins := " " + strings.Join(strings.Fields(fold(others)), " ")
	for _, word := range strings.Fields(fold(query)) {
		if !strings.Contains(name, word) && !strings.Contains(begins, " "+word) {
			return false
		}
	}
	return true
}

// plain are the letters with an accent of the languages of western and central Europe. A letter and
// its accent can also be two characters; then only the accent has to go.
var plain = strings.NewReplacer(letters(map[string]string{
	"a": "àáâãäåāăą", "c": "çćĉċč", "d": "ďđ", "e": "èéêëēĕėęě", "g": "ĝğġģ", "h": "ĥħ", "i": "ìíîïĩīĭįı", "j": "ĵ",
	"k": "ķ", "l": "ĺļľŀł", "n": "ñńņň", "o": "òóôõöøōŏő", "r": "ŕŗř", "s": "śŝşšș", "t": "ţťŧț", "u": "ùúûüũūŭůűų",
	"w": "ŵ", "y": "ýÿŷ", "z": "źżž", "ss": "ß", "ae": "æ", "oe": "œ",
	"": "\u0300\u0301\u0302\u0303\u0308\u030a\u030c\u0327\u0328",
})...)

func letters(accents map[string]string) []string {
	var out []string
	for letter, others := range accents {
		for _, other := range others {
			out = append(out, string(other), letter)
		}
	}
	return out
}

// fold writes a text without capitals and accents.
func fold(text string) string { return plain.Replace(strings.ToLower(text)) }
