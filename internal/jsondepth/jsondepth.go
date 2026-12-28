// SPDX-License-Identifier: MIT

// Package jsondepth looks at how deep a JSON text is nested before anything reads it. The reader of Go calls
// itself for every level, up to ten thousand of them. In a browser the stack ends long before that, and with it
// the app: a file of nothing but brackets is enough. Whatever comes from outside is therefore asked about first.
package jsondepth

// most is far more than any file of the app has.
const most = 200

// Exceeds reports whether a text is nested deeper than anything the app reads. The text need not be JSON.
func Exceeds[T ~string | ~[]byte](text T) bool {
	depth, quoted := 0, false
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case quoted && c == '\\':
			i++
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '[' || c == '{':
			if depth++; depth > most {
				return true
			}
		case c == ']' || c == '}':
			depth--
		}
	}
	return false
}
