// SPDX-License-Identifier: MIT

package ofx

import (
	"os"
	"strconv"
	"strings"
	"testing"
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
		if f[0] != "3" {
			continue
		}
		txt := unescapeReadVector(f[1])
		dec, err := strconv.Atoi(f[2])
		if err != nil {
			t.Fatalf("line %d: %v", i+1, err)
		}
		wantOK := f[3] == "1"
		wantVal, err := strconv.ParseInt(f[4], 10, 64)
		if err != nil {
			t.Fatalf("line %d: %v", i+1, err)
		}
		got, err := ParseAmount(txt, dec)
		if wantOK {
			if err != nil || got != wantVal {
				t.Fatalf("line %d: ParseAmount(%q, %d) = %d, %v; want %d", i+1, txt, dec, got, err, wantVal)
			}
		} else if err == nil {
			t.Fatalf("line %d: ParseAmount(%q, %d) = %d; want error", i+1, txt, dec, got)
		}
		checked++
	}
	if checked < 100 {
		t.Fatalf("checked %d kind-3 rows, want at least 100", checked)
	}
}
