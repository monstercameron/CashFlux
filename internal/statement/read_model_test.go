// SPDX-License-Identifier: MIT

package statement

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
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
	checked := 0
	for i, line := range lines {
		f := strings.Split(line, "\t")
		if f[0] != "4" {
			continue
		}
		checkStatementAmountRow(t, i+1, f)
		checked++
	}
	if checked < 100 {
		t.Fatalf("checked %d kind-4 rows, want at least 100", checked)
	}
}

func checkStatementAmountRow(t *testing.T, line int, f []string) {
	t.Helper()
	hasAmt := f[1] == "1"
	dir := f[2] == "1"
	card := f[3] == "1"
	outNeg := f[4] == "1"
	turned := f[5] == "1"
	amtCell := unescapeReadVector(f[6])
	outCell := unescapeReadVector(f[7])
	inCell := unescapeReadVector(f[8])
	dirWord := unescapeReadVector(f[9])
	dec, err := strconv.Atoi(f[10])
	if err != nil {
		t.Fatalf("line %d: %v", line, err)
	}
	decMark := firstRune(f[11])
	wantOK := f[12] == "1"
	wantVal, err := strconv.ParseInt(f[13], 10, 64)
	if err != nil {
		t.Fatalf("line %d: %v", line, err)
	}
	layout := NoLayout()
	if hasAmt {
		layout.Amount = 0
		if dir {
			layout.Direction = 3
		}
	} else {
		layout.Out = 1
		layout.In = 2
	}
	r := reader{
		Reading:     Reading{Layout: layout, Decimal: decMark, Turned: turned, Card: card},
		decimals:    dec,
		directed:    dir,
		outNegative: outNeg,
	}
	got, ok := r.amount([]string{amtCell, outCell, inCell, dirWord})
	if ok != wantOK || (wantOK && got != wantVal) {
		t.Fatalf("line %d: reader.amount(%q,%q,%q,%q) = %d, %v; want %d, %v",
			line, amtCell, outCell, inCell, dirWord, got, ok, wantVal, wantOK)
	}
}
