// SPDX-License-Identifier: MIT

package planning

import (
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
)

// TestEvaluatePlanMatchesTheProvedModel compares planning.MonthlyNetChecked and EvaluateChecked
// (including runwayFromCurve depletion) against formal/lean/CashFlux/PlanningPages.lean via
// formal/lean/vectors/planning-pages.tsv.
func TestEvaluatePlanMatchesTheProvedModel(t *testing.T) {
	rows := leanvectors.Lines(t, "planning-pages.tsv")
	checked := 0
	for i, line := range rows {
		f := strings.Split(line, "\t")
		if f[0] != "3" {
			continue
		}
		checked++
		if len(f) != 8 {
			t.Fatalf("row %d: got %d cols, want 8", i+1, len(f))
		}
		parse := func(s string) int64 {
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil {
				t.Fatalf("row %d parse %q: %v", i+1, s, err)
			}
			return n
		}
		start, m1, m2 := parse(f[1]), parse(f[2]), parse(f[3])
		horizon := int(parse(f[4]))
		wantMonthly, wantEnd := parse(f[5]), parse(f[6])
		wantDepletes := f[7] == "1"

		p := domain.Plan{
			ID:            "p1",
			Name:          "Test",
			StartBalance:  start,
			HorizonMonths: horizon,
			Items: []domain.PlanItem{
				{Kind: domain.PlanItemRecurring, Label: "A", Amount: m1},
				{Kind: domain.PlanItemRecurring, Label: "B", Amount: m2},
			},
		}
		got, err := EvaluateChecked(p)
		if err != nil {
			t.Fatalf("row %d: EvaluateChecked: %v", i+1, err)
		}
		if got.MonthlyNet != wantMonthly || got.EndBalance != wantEnd || got.Depletes != wantDepletes {
			t.Fatalf("row %d: got (monthly=%d, end=%d, depletes=%v), want (%d, %d, %v)",
				i+1, got.MonthlyNet, got.EndBalance, got.Depletes, wantMonthly, wantEnd, wantDepletes)
		}
	}
	if checked < 5 {
		t.Fatalf("only checked %d kind-3 rows", checked)
	}
}
