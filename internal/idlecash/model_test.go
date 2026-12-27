// SPDX-License-Identifier: MIT

package idlecash

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestIdleCashMatchesTheProvedModel compares Evaluate against
// formal/lean/CashFlux/YieldChecks.lean via formal/lean/vectors/yield-checks.tsv (kind 1).
func TestIdleCashMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "yield-checks.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	checked := 0
	for scanner := bufio.NewScanner(file); scanner.Scan(); {
		fields := strings.Split(strings.TrimRight(scanner.Text(), "\r"), "\t")
		if len(fields) != 23 {
			t.Fatalf("yield-checks.tsv line has %d fields, want 23", len(fields))
		}
		if fields[0] != "1" {
			continue
		}
		v := make([]int64, 11)
		for j := range 11 {
			v[j], err = strconv.ParseInt(fields[j], 10, 64)
			if err != nil {
				t.Fatalf("field %d: %v", j, err)
			}
		}

		liquid, committed := v[1], v[2]
		benchNum, benchDen := v[3], v[4]
		threshold := v[5]
		wantCommitted, wantIdle, wantAnnual, wantMonthly := v[6], v[7], v[8], v[9]
		wantFlag := v[10] == 1

		bench := 0.0
		if benchDen > 0 {
			bench = float64(benchNum) / float64(benchDen)
		}
		got := Evaluate(Inputs{
			LiquidMinor:         liquid,
			CommittedMinor:      committed,
			BenchmarkAPRPercent: bench,
			ThresholdMinor:      threshold,
		})
		if got.CommittedMinor != wantCommitted ||
			got.IdleMinor != wantIdle ||
			got.ForgoneAnnualMinor != wantAnnual ||
			got.ForgoneMonthlyMinor != wantMonthly ||
			got.Flag != wantFlag {
			t.Fatalf("vector %d: Evaluate(liq=%d com=%d bench=%d/%d thr=%d) = %+v, want (com=%d idle=%d ann=%d mon=%d flag=%v)",
				checked, liquid, committed, benchNum, benchDen, threshold, got,
				wantCommitted, wantIdle, wantAnnual, wantMonthly, wantFlag)
		}
		checked++
	}
	if checked < 350 {
		t.Fatalf("checked only %d idlecash vectors, want >= 350", checked)
	}
}
