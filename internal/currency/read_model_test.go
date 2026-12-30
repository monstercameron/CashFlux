// SPDX-License-Identifier: MIT

package currency

import (
	"os"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func unescapeReadVector(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			switch s[i] {
			case 't':
				b.WriteByte('\t')
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case '\\':
				b.WriteByte('\\')
			default:
				b.WriteByte('\\')
				b.WriteByte(s[i])
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// The figures come from the Lean model in formal/lean/CashFlux/ReadNumbers.lean.
func TestReadingMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile("../../formal/lean/vectors/read-numbers.tsv")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 1000 {
		t.Fatalf("%d lines, want at least 1000", len(lines))
	}
	checked := 0
	for i, line := range lines {
		f := strings.Split(line, "\t")
		if f[0] != "7" {
			continue
		}
		txt := unescapeReadVector(f[1])
		wantOK := f[2] == "1"
		got, err := ParseQuote(txt)
		if wantOK {
			want, werr := money.ParseRate(f[3] + "/" + f[4])
			if werr != nil {
				t.Fatalf("line %d: ParseRate(%s/%s): %v", i+1, f[3], f[4], werr)
			}
			if err != nil || got.Cmp(want) != 0 {
				t.Fatalf("line %d: ParseQuote(%q) = %v, %v; want %v", i+1, txt, got, err, want)
			}
		} else if err == nil {
			t.Fatalf("line %d: ParseQuote(%q) = %v; want error", i+1, txt, got)
		}
		checked++
	}
	if checked < 80 {
		t.Fatalf("checked %d kind-7 rows, want at least 80", checked)
	}
}
