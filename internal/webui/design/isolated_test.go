// SPDX-License-Identifier: MIT

package design

import "testing"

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
	} {
		if got := Isolated(name); got != want {
			t.Errorf("Isolated(%+q) is %+q, want %+q", name, got, want)
		}
	}
}
