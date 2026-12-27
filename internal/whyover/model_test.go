// SPDX-License-Identifier: MIT

package whyover_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/whyover"
)

// TestWhyOverMatchesTheProvedModel checks whyover.Explain against the Lean model in
// formal/lean/CashFlux/BudgetMoves.lean via budget-moves-explain.tsv (kind 0),
// including 10^15 minor-unit amounts that previously overflowed int64.
func TestWhyOverMatchesTheProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "budget-moves-explain.tsv")
	checked := 0
	for idx, line := range lines {
		v := parseInts(t, idx+1, line)
		if v[0] != 0 {
			continue
		}
		checked++
		in := whyover.Input{
			LimitMinor:      v[1],
			SpentMinor:      v[2],
			TopDriverMinor:  v[3],
			Count:           int(v[4]),
			PriorSpentMinor: v[5],
			PriorCount:      int(v[6]),
			ElapsedBP:       int(v[7]),
			ProjectedMinor:  v[8],
		}
		got, ok := whyover.Explain(in)
		wantSome := v[9] == 1
		if !wantSome {
			if ok || got.Reason != whyover.ReasonNone {
				t.Fatalf("row %d: Explain(%+v) = (%+v, %t), want (ReasonNone, false)", idx+1, in, got, ok)
			}
			continue
		}
		if !ok {
			t.Fatalf("row %d: Explain(%+v) returned ok=false, want reason=%d", idx+1, in, v[10])
		}
		wantReason := whyover.Reason(v[10])
		if got.Reason != wantReason || got.OverMinor != v[11] || got.ProjectedOverMinor != v[12] ||
			got.TopDriverShareBP != int(v[13]) || got.AvgMinor != v[14] || got.PriorAvgMinor != v[15] {
			t.Fatalf("row %d: Explain(%+v) = %+v, want reason=%v over=%d projOver=%d share=%d avg=%d priorAvg=%d",
				idx+1, in, got, wantReason, v[11], v[12], v[13], v[14], v[15])
		}
	}
	if checked < 50 {
		t.Fatalf("checked only %d whyover vectors, want >= 50", checked)
	}
}

func parseInts(t *testing.T, row int, line string) []int64 {
	t.Helper()
	fields := strings.Split(strings.TrimRight(line, "\r"), "\t")
	out := make([]int64, len(fields))
	for i, f := range fields {
		n, err := strconv.ParseInt(f, 10, 64)
		if err != nil {
			t.Fatalf("row %d field %d (%q): %v", row, i, f, err)
		}
		out[i] = n
	}
	return out
}
