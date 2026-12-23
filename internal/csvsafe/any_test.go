// SPDX-License-Identifier: MIT

package csvsafe

import (
	"strings"
	"testing"
)

// safe checks what holds for any text: a spreadsheet does not take the exported cell for a formula, and
// reading it back gives the same text.
func safe(t *testing.T, value string) {
	t.Helper()
	cell := Guard(value)
	if NeedsGuard(cell) || cell != "" && strings.ContainsRune("=+-@\t\r", rune(cell[0])) {
		t.Errorf("Guard(%q) = %q, which a spreadsheet can take for a formula", value, cell)
	}
	if got := Restore(cell); got != value {
		t.Errorf("Restore(Guard(%q)) = %q", value, got)
	}
}

// Every text of up to five of the characters that matter, so that no order of quotes and signs is missed.
func TestAnyTextIsSafeAndComesBack(t *testing.T) {
	texts := []string{""}
	for range 5 {
		var longer []string
		for _, text := range texts {
			safe(t, text)
			for _, c := range "'=+-@\t\r a" {
				longer = append(longer, text+string(c))
			}
		}
		texts = longer
	}
	for _, text := range texts {
		safe(t, text)
	}
}

func FuzzGuard(f *testing.F) {
	for _, seed := range []string{"", "'", "''=1", "=1+1", "\u2212 5", "\xff=", "'\t"} {
		f.Add(seed)
	}
	f.Fuzz(safe)
}
