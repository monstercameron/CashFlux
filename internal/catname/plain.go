// SPDX-License-Identifier: MIT

package catname

import (
	"strings"
	"unicode"
)

// letters are the plain forms of Latin letters with accents, by their lower case.
var letters = func() map[rune]string {
	out := map[rune]string{'ß': "ss", 'æ': "ae", 'œ': "oe", 'þ': "th"}
	for plain, accented := range map[string]string{
		"a": "àáâãäåāăą", "c": "çćĉċč", "d": "ďđð", "e": "èéêëēĕėęě", "g": "ĝğġģ", "h": "ĥħ", "i": "ìíîïĩīĭįı", "j": "ĵ", "k": "ķ",
		"l": "ĺļľŀł", "n": "ñńņňŋ", "o": "òóôõöøōŏőơ", "r": "ŕŗř", "s": "śŝşšș", "t": "ţťŧț", "u": "ùúûüũūŭůűųư", "w": "ŵ", "y": "ýÿŷ", "z": "źżž",
	} {
		for _, letter := range accented {
			out[letter] = plain
		}
	}
	return out
}()

// Plain returns a name in lower case, with single spaces and without accents, for searching.
func Plain(name string) string {
	var out strings.Builder
	for _, letter := range strings.ToLower(Normalize(name)) {
		if unicode.Is(unicode.Mn, letter) { // an accent of its own, after its letter
			continue
		}
		if base, ok := letters[letter]; ok {
			out.WriteString(base)
			continue
		}
		out.WriteRune(letter)
	}
	return out.String()
}
