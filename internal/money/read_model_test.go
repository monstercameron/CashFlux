// SPDX-License-Identifier: MIT

package money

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
	checked0, checked1 := 0, 0
	for i, line := range lines {
		f := strings.Split(line, "\t")
		switch f[0] {
		case "0":
			checkMoneyFormatRow(t, i+1, f)
			checked0++
		case "1":
			checkMoneyParseRow(t, i+1, f)
			checked1++
		}
	}
	if checked0 < 200 || checked1 < 40 {
		t.Fatalf("checked %d kind-0 and %d kind-1 rows", checked0, checked1)
	}
}

func checkMoneyFormatRow(t *testing.T, line int, f []string) {
	t.Helper()
	amt, err := strconv.ParseInt(f[1], 10, 64)
	if err != nil {
		t.Fatalf("line %d: %v", line, err)
	}
	dec, err := strconv.Atoi(f[2])
	if err != nil {
		t.Fatalf("line %d: %v", line, err)
	}
	sym, wantPlain, wantGroup, wantAcct := f[3], f[4], f[5], f[6]
	plain, err := FormatMinorChecked(amt, dec)
	if err != nil || plain != wantPlain {
		t.Fatalf("line %d: FormatMinorChecked(%d, %d) = %q, %v; want %q", line, amt, dec, plain, err, wantPlain)
	}
	if got := Group(plain); got != wantGroup {
		t.Fatalf("line %d: Group(%q) = %q; want %q", line, plain, got, wantGroup)
	}
	acct, err := FormatAccountingChecked(amt, dec, sym)
	if err != nil || acct != wantAcct {
		t.Fatalf("line %d: FormatAccountingChecked(%d, %d, %q) = %q, %v; want %q", line, amt, dec, sym, acct, err, wantAcct)
	}
	back, err := ParseMinor(plain, dec)
	if err != nil || back != amt {
		t.Fatalf("line %d: ParseMinor(%q, %d) = %d, %v; want %d", line, plain, dec, back, err, amt)
	}
}

func checkMoneyParseRow(t *testing.T, line int, f []string) {
	t.Helper()
	txt := unescapeReadVector(f[1])
	dec, err := strconv.Atoi(f[2])
	if err != nil {
		t.Fatalf("line %d: %v", line, err)
	}
	wantOK := f[3] == "1"
	wantVal, err := strconv.ParseInt(f[4], 10, 64)
	if err != nil {
		t.Fatalf("line %d: %v", line, err)
	}
	got, err := ParseMinor(txt, dec)
	if wantOK {
		if err != nil || got != wantVal {
			t.Fatalf("line %d: ParseMinor(%q, %d) = %d, %v; want %d", line, txt, dec, got, err, wantVal)
		}
	} else if err == nil {
		t.Fatalf("line %d: ParseMinor(%q, %d) = %d; want error", line, txt, dec, got)
	}
}
