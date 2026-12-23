// SPDX-License-Identifier: MIT

package textutil

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// longName is how many letters a name needs before a bank may write something right behind it.
const longName = 7

// Names reports whether a text has a name in it, in whatever case. It has to start a word, and a
// short one has to end one too: "Max" is not in "CarMax", and "Apple" not in "Applebee's". Banks
// leave out spaces, so a long one may go on: "Spotify" is in "SPOTIFYUSA".
func Names(text, name string) bool {
	text, name = strings.ToLower(text), strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return false
	}
	goesOn := utf8.RuneCountInString(name) >= longName
	for from := 0; ; {
		at := strings.Index(text[from:], name)
		if at < 0 {
			return false
		}
		start, end := from+at, from+at+len(name)
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		after, _ := utf8.DecodeRuneInString(text[end:])
		if !inWord(before) && (goesOn || !inWord(after)) {
			return true
		}
		from = end
	}
}

func inWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
