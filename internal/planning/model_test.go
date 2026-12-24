// SPDX-License-Identifier: MIT

package planning

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// The figures come from the Lean model. Percentages are in hundredths.
func TestProjectionMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile("../../formal/lean/vectors/plan.tsv")
	if err != nil {
		t.Fatal(err)
	}
	number := func(s string) int64 {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 1000 {
		t.Fatalf("%d lines", len(lines))
	}
	for _, line := range lines {
		f := strings.Split(line, "\t")
		var want []int64
		for _, balance := range strings.Split(f[6], ",") {
			want = append(want, number(balance))
		}
		p := domain.Plan{
			StartBalance: number(f[0]), HorizonMonths: len(want), AnnualReturnPct: float64(number(f[1])) / 100,
			Items: []domain.PlanItem{
				{Kind: domain.PlanItemRecurring, Amount: number(f[2]), AnnualGrowthPct: float64(number(f[3])) / 100},
				{Kind: domain.PlanItemOneTime, Amount: number(f[4]), Month: int(number(f[5]))},
			},
		}
		got, err := ProjectChecked(p)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("%+v\n got %v, %v\nwant %v", p, got, err, want)
		}
	}
}
