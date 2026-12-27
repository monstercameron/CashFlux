// SPDX-License-Identifier: MIT

package amountmath

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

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

func firstRune(s string) rune {
	if s == "" {
		return 0
	}
	r, _ := utf8.DecodeRuneInString(s)
	return r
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
	checked0, checked2 := 0, 0
	for i, line := range lines {
		f := strings.Split(line, "\t")
		switch f[0] {
		case "0":
			checkWrittenRoundTrip(t, i+1, f)
			checked0++
		case "2":
			checkWrittenRow(t, i+1, f)
			checked2++
		}
	}
	if checked0 < 200 || checked2 < 300 {
		t.Fatalf("checked %d kind-0 and %d kind-2 rows", checked0, checked2)
	}
}

func checkWrittenRoundTrip(t *testing.T, line int, f []string) {
	t.Helper()
	amt, err := strconv.ParseInt(f[1], 10, 64)
	if err != nil {
		t.Fatalf("line %d: %v", line, err)
	}
	dec, err := strconv.Atoi(f[2])
	if err != nil {
		t.Fatalf("line %d: %v", line, err)
	}
	grp := f[5]
	got, err := Read(grp, dec, Separators{Decimal: '.', Group: ','})
	if err != nil || got != amt {
		t.Fatalf("line %d: Read(%q, %d) = %d, %v; want %d", line, grp, dec, got, err, amt)
	}
	if amt < 0 {
		copied := "\u2212\u2060" + strings.TrimPrefix(grp, "-")
		gotCopy, err := Read(copied, dec, Separators{Decimal: '.', Group: ','})
		if err != nil || gotCopy != amt {
			t.Fatalf("line %d: Read(%q, %d) = %d, %v; want %d", line, copied, dec, gotCopy, err, amt)
		}
	}
	if dec <= money.MaxDecimals && strings.Contains(symbols, f[3]) {
		acct := f[6]
		gotAcct, err := Read(acct, dec, Separators{Decimal: '.', Group: ','})
		if err != nil || gotAcct != amt {
			t.Fatalf("line %d: Read(%q, %d) = %d, %v; want %d", line, acct, dec, gotAcct, err, amt)
		}
	}
}

func checkWrittenRow(t *testing.T, line int, f []string) {
	t.Helper()
	txt := unescapeReadVector(f[1])
	dec, err := strconv.Atoi(f[2])
	if err != nil {
		t.Fatalf("line %d: %v", line, err)
	}
	sep := Separators{Decimal: firstRune(f[3]), Group: firstRune(f[4])}
	wantOK := f[5] == "1"
	wantVal, err := strconv.ParseInt(f[6], 10, 64)
	if err != nil {
		t.Fatalf("line %d: %v", line, err)
	}
	got, err := Read(txt, dec, sep)
	if wantOK {
		if err != nil || got != wantVal {
			t.Fatalf("line %d: Read(%q, %d, %+v) = %d, %v; want %d", line, txt, dec, sep, got, err, wantVal)
		}
	} else if err == nil {
		t.Fatalf("line %d: Read(%q, %d, %+v) = %d; want error", line, txt, dec, sep, got)
	}
}
