// SPDX-License-Identifier: MIT

package reports

import (
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

func parseLargestItems(t *testing.T, s string) []Line {
	t.Helper()
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ";")
	out := make([]Line, len(parts))
	for i, raw := range parts {
		kv := strings.Split(raw, ":")
		amt, err := strconv.ParseInt(kv[0], 10, 64)
		if err != nil {
			t.Fatalf("parseInt64(%q): %v", kv[0], err)
		}
		pct, err := strconv.Atoi(kv[1])
		if err != nil {
			t.Fatalf("atoi(%q): %v", kv[1], err)
		}
		p := pct
		out[i] = Line{Amount: money.New(amt, "USD"), Percent: &p}
	}
	return out
}

// TestLargestMatchesTheProvedModel verifies (*report).largest in
// internal/kernel/reports/lists.go against formal/lean/vectors/shared-costs-reports.tsv.
func TestLargestMatchesTheProvedModel(t *testing.T) {
	var r report
	checked := 0
	for idx, line := range leanvectors.Lines(t, "shared-costs-reports.tsv") {
		f := strings.Split(line, "\t")
		if f[0] != "largest" {
			continue
		}
		lineNo := idx + 1
		checked++
		most, _ := strconv.Atoi(f[1])
		in := parseLargestItems(t, f[2])
		want := parseLargestItems(t, f[3])
		wantSumAmt, _ := strconv.ParseInt(f[4], 10, 64)
		wantSumPct, _ := strconv.Atoi(f[5])

		// Append a trailing NoRate line to verify it stays untouched at the end.
		noRate := Line{Kind: NoRate, Amount: money.New(777, "JPY")}
		got, err := r.largest(append(in, noRate), most)
		if err != nil {
			t.Fatalf("line %d: largest err = %v", lineNo, err)
		}
		if len(got) != len(want)+1 || got[len(got)-1].Kind != NoRate || got[len(got)-1].Amount != noRate.Amount {
			t.Fatalf("line %d: trailing NoRate not preserved: %+v", lineNo, got)
		}
		var sumAmt int64
		var sumPct int
		for i, w := range want {
			g := got[i]
			if g.Amount != w.Amount || g.Percent == nil || *g.Percent != *w.Percent {
				t.Fatalf("line %d: row %d = (%v, %v), want (%v, %d)", lineNo, i, g.Amount, g.Percent, w.Amount, *w.Percent)
			}
			sumAmt += g.Amount.Amount
			sumPct += *g.Percent
		}
		if sumAmt != wantSumAmt || sumPct != wantSumPct {
			t.Fatalf("line %d: sums = (%d, %d), want (%d, %d)", lineNo, sumAmt, sumPct, wantSumAmt, wantSumPct)
		}
	}
	if checked < 30 {
		t.Fatalf("too few largest vectors checked: %d", checked)
	}
}
