// SPDX-License-Identifier: MIT

package textdecode

import (
	"strings"
	"unicode/utf8"
)

// mostStray is how many characters of a text there are at least for each NUL that a program left in it.
const mostStray = 20

// WithoutNUL takes the few NUL characters out of a text that some programs leave in their files. With many of them it
// is no text at all, and the answer is false.
func WithoutNUL(text string) (string, bool) {
	n := strings.Count(text, "\x00")
	if n == 0 {
		return text, true
	}
	if n*mostStray > utf8.RuneCountInString(text) {
		return "", false
	}
	return strings.ReplaceAll(text, "\x00", ""), true
}
