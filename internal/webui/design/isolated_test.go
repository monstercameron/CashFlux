// SPDX-License-Identifier: MIT

package design

import (
	"testing"
	"unicode"
)

func testBidiTurns(r rune) bool {
	return r == '\u200f' || r == '\u061c' || r >= '\u202a' && r <= '\u202e' || r == '\u2066' || r == '\u2067' ||
		unicode.In(r, unicode.Hebrew, unicode.Arabic, unicode.Syriac, unicode.Thaana, unicode.Nko)
}

// TestANameTurnsNothingBesideIt is for names that would turn the text beside them around. "Caja \u202eabc" has a mark that
// nobody sees and that comes along with copied text: an account that holds $24,483 said "384,42$".
func TestANameTurnsNothingBesideIt(t *testing.T) {
	for name, want := range map[string]string{
		"Joint Checking":         "Joint Checking",
		"":                       "",
		"عمل":                    "\u2068عمل\u2069",
		"Caja \u202eabc":         "\u2068Caja \u202eabc\u2069", // the end of the isolate ends the override too
		"\u202bCaja":             "\u2068\u202bCaja\u2069",
		"\u2067Caja":             "\u2068\u2067Caja\u2069\u2069",
		"\u2067Caja\u2069 2":     "\u2068\u2067Caja\u2069 2\u2069",
		"\u2068عمل\u2069 and me": "\u2068عمل\u2069 and me", // a list whose names are isolated already
		"\u2068a\u2069, \u2068b": "\u2068a\u2069, \u2068b\u2069",
		// Bidi marks that can slip around naive isolation: RLM, unmatched PDI, or turning text after an isolate.
		"Caja\u200f":               "\u2068Caja\u200f\u2069",
		"Caja \u2069\u202eabc":     "\u2068Caja \u2068\u2069\u202eabc\u2069",
		"\u2068a\u2069 \u202eabc":  "\u2068\u2068a\u2069 \u202eabc\u2069",
		"\u2068a\u2069 عمل":        "\u2068\u2068a\u2069 عمل\u2069",
		"Caja \u2069":              "\u2068Caja \u2068\u2069\u2069",
	} {
		if got := Isolated(name); got != want {
			t.Errorf("Isolated(%+q) is %+q, want %+q", name, got, want)
		}
		if again := Isolated(want); again != want {
			t.Errorf("Isolated(Isolated(%+q)) = %+q, want idempotent %+q", name, again, want)
		}
	}
}

func FuzzIsolated(f *testing.F) {
	for _, seed := range []string{
		"", "Joint Checking", "عمل", "Caja \u202eabc", "Caja\u200f", "Caja \u2069\u202eabc",
		"\u2068a\u2069 \u202eabc", "\u2069\u2069\u2068\u202e", "\u061c123",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		out := Isolated(s)
		depth := 0
		for _, r := range out {
			switch {
			case r >= '\u2066' && r <= '\u2068':
				depth++
			case r == '\u2069':
				if depth == 0 {
					t.Fatalf("Isolated(%+q) = %+q has unmatched PDI (U+2069) that can break an outer isolate", s, out)
				}
				depth--
			case depth == 0 && testBidiTurns(r):
				t.Fatalf("Isolated(%+q) = %+q leaves turning rune %U outside an isolate", s, out, r)
			}
		}
		if depth != 0 {
			t.Fatalf("Isolated(%+q) = %+q leaves %d open isolate(s)", s, out, depth)
		}
		if again := Isolated(out); again != out {
			t.Fatalf("Isolated is not idempotent on %+q: first %+q, second %+q", s, out, again)
		}
	})
}
