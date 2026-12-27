// SPDX-License-Identifier: MIT

package quantity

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
		if f[0] != "6" {
			continue
		}
		switch f[1] {
		case "0":
			checkQuantityRoundTrip(t, i+1, f)
		case "1":
			checkQuantityParseAndNearest(t, i+1, f)
		case "2":
			checkQuantityMinor(t, i+1, f)
		}
		checked++
	}
	if checked < 500 {
		t.Fatalf("checked %d kind-6 rows, want at least 500", checked)
	}
}

func checkQuantityRoundTrip(t *testing.T, line int, f []string) {
	t.Helper()
	q, err := strconv.ParseInt(f[2], 10, 64)
	if err != nil {
		t.Fatalf("line %d: %v", line, err)
	}
	wantText := f[3]
	gotText := Decimal(q).String()
	if gotText != wantText {
		t.Fatalf("line %d: Decimal(%d).String() = %q; want %q", line, q, gotText, wantText)
	}
	back, err := Parse(gotText)
	if err != nil || int64(back) != q {
		t.Fatalf("line %d: Parse(%q) = %d, %v; want %d", line, gotText, back, err, q)
	}
	near, err := Nearest(gotText)
	if err != nil || near != back {
		t.Fatalf("line %d: Nearest(%q) = %d, %v; want %d", line, gotText, near, err, back)
	}
}

func checkQuantityParseAndNearest(t *testing.T, line int, f []string) {
	t.Helper()
	txt := unescapeReadVector(f[2])
	wantParseOK := f[3] == "1"
	wantParse, err := strconv.ParseInt(f[4], 10, 64)
	if err != nil {
		t.Fatalf("line %d: %v", line, err)
	}
	wantNearOK := f[5] == "1"
	wantNear, err := strconv.ParseInt(f[6], 10, 64)
	if err != nil {
		t.Fatalf("line %d: %v", line, err)
	}
	gotP, errP := Parse(txt)
	if wantParseOK {
		if errP != nil || int64(gotP) != wantParse {
			t.Fatalf("line %d: Parse(%q) = %d, %v; want %d", line, txt, gotP, errP, wantParse)
		}
	} else if errP == nil {
		t.Fatalf("line %d: Parse(%q) = %d; want error", line, txt, gotP)
	}
	gotN, errN := Nearest(txt)
	if wantNearOK {
		if errN != nil || int64(gotN) != wantNear {
			t.Fatalf("line %d: Nearest(%q) = %d, %v; want %d", line, txt, gotN, errN, wantNear)
		}
	} else if errN == nil {
		t.Fatalf("line %d: Nearest(%q) = %d; want error", line, txt, gotN)
	}
}

func checkQuantityMinor(t *testing.T, line int, f []string) {
	t.Helper()
	q, err := strconv.ParseInt(f[2], 10, 64)
	if err != nil {
		t.Fatalf("line %d: %v", line, err)
	}
	dec, err := strconv.Atoi(f[3])
	if err != nil {
		t.Fatalf("line %d: %v", line, err)
	}
	wantOK := f[4] == "1"
	wantVal, err := strconv.ParseInt(f[5], 10, 64)
	if err != nil {
		t.Fatalf("line %d: %v", line, err)
	}
	got, err := Decimal(q).Minor(dec)
	if wantOK {
		if err != nil || got != wantVal {
			t.Fatalf("line %d: Decimal(%d).Minor(%d) = %d, %v; want %d", line, q, dec, got, err, wantVal)
		}
	} else if err == nil {
		t.Fatalf("line %d: Decimal(%d).Minor(%d) = %d; want error", line, q, dec, got)
	}
}
