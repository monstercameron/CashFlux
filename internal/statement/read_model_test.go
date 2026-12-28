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
	outNeg, inNeg := f[4] == "1", f[5] == "1"
	turned := f[6] == "1"
	amtCell, outCell, inCell := unescapeReadVector(f[7]), unescapeReadVector(f[8]), unescapeReadVector(f[9])
	feeCell, dirWord := unescapeReadVector(f[10]), unescapeReadVector(f[11])
	dec, err := strconv.Atoi(f[12])
	if err != nil {
		t.Fatalf("line %d: %v", line, err)
	}
	decMark := firstRune(f[13])
	wantOK := f[14] == "1"
	wantVal, err := strconv.ParseInt(f[15], 10, 64)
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
	layout.Fee = 4
	r := reader{Reading: Reading{Layout: layout, Decimal: decMark, Card: card}, decimals: dec}
	w := ways{sign: 1, byWord: dir, outMinus: outNeg, inMinus: inNeg}
	if turned && hasAmt {
		w.sign = -1
	}
	e := r.entry(SourceLine{Cells: []string{amtCell, outCell, inCell, dirWord, feeCell}})
	if e.readable && dir && e.way == 0 {
		// A word that nobody knows moves nothing in the model, and is asked about in Go.
		if _, known := r.effect(e, w); known {
			t.Fatalf("line %d: %q has a direction", line, dirWord)
		}
		return
	}
	got, ok := int64(0), false
	if e.readable {
		got, ok = r.effect(e, w)
	}
	if ok != wantOK || (wantOK && got != wantVal) {
		t.Fatalf("line %d: the effect of %q,%q,%q,%q with a fee of %q is %d, %v; want %d, %v",
			line, amtCell, outCell, inCell, dirWord, feeCell, got, ok, wantVal, wantOK)
	}
}
