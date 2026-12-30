// SPDX-License-Identifier: MIT

package realizedrate

import (
	"bufio"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestRealizedRateMatchesTheProvedModel compares Measure and Shortfall
// (including posting/change order independence) against
// formal/lean/CashFlux/YieldChecks.lean via formal/lean/vectors/yield-checks.tsv (kind 0).
func TestRealizedRateMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "yield-checks.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	epoch := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	day := func(offset int64) time.Time { return epoch.AddDate(0, 0, int(offset)) }

	checked := 0
	for scanner := bufio.NewScanner(file); scanner.Scan(); {
		fields := strings.Split(strings.TrimRight(scanner.Text(), "\r"), "\t")
		if len(fields) != 23 {
			t.Fatalf("yield-checks.tsv line has %d fields, want 23", len(fields))
		}
		if fields[0] != "0" {
			continue
		}
		parseI64 := func(idx int) int64 {
			v, err := strconv.ParseInt(fields[idx], 10, 64)
			if err != nil {
				t.Fatalf("field %d (%q): %v", idx, fields[idx], err)
			}
			return v
		}
		parseBig := func(idx int) *big.Int {
			v, ok := new(big.Int).SetString(fields[idx], 10)
			if !ok {
				t.Fatalf("field %d (%q): invalid big int", idx, fields[idx])
			}
			return v
		}

		opening := parseI64(1)
		today := day(parseI64(2))
		statedBps := parseI64(3)
		postings := []Posting{
			{Date: day(parseI64(4)), Minor: parseI64(5)},
			{Date: day(parseI64(6)), Minor: parseI64(7)},
			{Date: day(parseI64(8)), Minor: parseI64(9)},
			{Date: day(parseI64(10)), Minor: parseI64(11)},
		}
		changes := []Change{
			{Date: day(parseI64(12)), Minor: parseI64(13)},
			{Date: day(parseI64(14)), Minor: parseI64(15)},
		}

		wantKnown := parseI64(16) == 1
		wantRateNum := parseBig(17)
		wantRateDen := parseBig(18)
		wantTotal := parseI64(19)
		wantPostings := int(parseI64(20))
		wantDays := int(parseI64(21))
		wantShortfall := parseI64(22) == 1

		got := Measure(postings, opening, changes, today)
		if got.Known != wantKnown {
			t.Fatalf("vector %d: Known = %v, want %v (got=%+v)", checked, got.Known, wantKnown, got)
		}
		if wantKnown {
			if got.TotalMinor != wantTotal || got.Postings != wantPostings || got.Days != wantDays {
				t.Fatalf("vector %d: got (total=%d postings=%d days=%d), want (%d %d %d)",
					checked, got.TotalMinor, got.Postings, got.Days, wantTotal, wantPostings, wantDays)
			}
			wantPct, _ := new(big.Rat).SetFrac(wantRateNum, wantRateDen).Float64()
			if math.Abs(got.AnnualPct-wantPct) > 1e-12*math.Max(1, math.Abs(wantPct)) {
				t.Fatalf("vector %d: AnnualPct = %.15g, want %.15g", checked, got.AnnualPct, wantPct)
			}
		}

		// Order independence: reverse both postings and changes.
		revP := slices.Clone(postings)
		slices.Reverse(revP)
		revC := slices.Clone(changes)
		slices.Reverse(revC)
		if gotRev := Measure(revP, opening, revC, today); gotRev != got {
			t.Fatalf("vector %d: order changed Measure: %+v vs %+v", checked, got, gotRev)
		}

		// Shortfall check against stated rate.
		statedPct := float64(statedBps) / 100.0
		shortPct, under := Shortfall(got, statedPct)
		if under != wantShortfall {
			t.Fatalf("vector %d: Shortfall(%.6g, %.2f) = (%.6g, %v), want under=%v",
				checked, got.AnnualPct, statedPct, shortPct, under, wantShortfall)
		}
		if under && math.Abs(shortPct-(statedPct-got.AnnualPct)) > 1e-12 {
			t.Fatalf("vector %d: shortPct = %g, want %g", checked, shortPct, statedPct-got.AnnualPct)
		}
		if !under && shortPct != 0 {
			t.Fatalf("vector %d: non-shortfall returned shortPct=%g", checked, shortPct)
		}
		checked++
	}
	if checked < 350 {
		t.Fatalf("checked only %d realizedrate vectors, want >= 350", checked)
	}
}
