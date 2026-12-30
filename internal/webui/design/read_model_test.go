// SPDX-License-Identifier: MIT

package design

import (
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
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
	raw, err := os.ReadFile("../../../formal/lean/vectors/read-numbers.tsv")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 1000 {
		t.Fatalf("%d lines, want at least 1000", len(lines))
	}
	checked0, checked5 := 0, 0
	for i, line := range lines {
		f := strings.Split(line, "\t")
		switch f[0] {
		case "0":
			if checkPageWriteRead(t, i+1, f) {
				checked0++
			}
		case "5":
			checkPageAmountRow(t, i+1, f)
			checked5++
		}
	}
	if checked0 < 150 || checked5 < 100 {
		t.Fatalf("checked %d kind-0 and %d kind-5 rows", checked0, checked5)
	}
}

func checkPageWriteRead(t *testing.T, line int, f []string) bool {
	t.Helper()
	dec, err := strconv.Atoi(f[2])
	if err != nil {
		t.Fatalf("line %d: %v", line, err)
	}
	code := ""
	switch dec {
	case 0:
		code = "JPY"
	case 2:
		code = "USD"
	case 3:
		code = "KWD"
	default:
		return false
	}
	amt, err := strconv.ParseInt(f[1], 10, 64)
	if err != nil {
		t.Fatalf("line %d: %v", line, err)
	}
	written := writeAmount(amt, code)
	if written != f[5] {
		t.Fatalf("line %d: writeAmount(%d, %q) = %q; want %q", line, amt, code, written, f[5])
	}
	back, wrong := readAmount(written, code)
	if !wrong.Zero() || back != amt {
		t.Fatalf("line %d: readAmount(%q, %q) = %d, %+v; want %d", line, written, code, back, wrong, amt)
	}
	if amt < 0 {
		copied := "\u2212\u2060" + strings.TrimPrefix(written, "-")
		gotCopy, wrongCopy := readAmount(copied, code)
		if !wrongCopy.Zero() || gotCopy != amt {
			t.Fatalf("line %d: readAmount(%q, %q) = %d, %+v; want %d", line, copied, code, gotCopy, wrongCopy, amt)
		}
	}
	return true
}

func checkPageAmountRow(t *testing.T, line int, f []string) {
	t.Helper()
	txt := unescapeReadVector(f[1])
	code := f[2]
	wantOK := f[4] == "1"
	wantVal, err := strconv.ParseInt(f[5], 10, 64)
	if err != nil {
		t.Fatalf("line %d: %v", line, err)
	}
	got, wrong := readAmount(txt, code)
	if wantOK {
		if !wrong.Zero() || got != wantVal {
			t.Fatalf("line %d: readAmount(%q, %q) = %d, %+v; want %d", line, txt, code, got, wrong, wantVal)
		}
		return
	}
	// The model knows only points before the decimals. Where a comma stands for one, the text means what it means
	// with a point: that step has its own model, which internal/money/comma_model_test.go compares.
	if pointed, err := money.PointDecimals(txt, currency.Decimals(code)); err == nil && pointed != txt {
		if want, why := readAmount(pointed, code); got != want || !reflect.DeepEqual(wrong, why) {
			t.Fatalf("line %d: readAmount(%q, %q) = %d, %+v; %q is %d, %+v", line, txt, code, got, wrong, pointed, want, why)
		}
	} else if wrong.Zero() {
		t.Fatalf("line %d: readAmount(%q, %q) = %d; want refusal", line, txt, code, got)
	}
}
