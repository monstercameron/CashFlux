// SPDX-License-Identifier: MIT

package planning

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// A plan that changes nothing is the forecast without a plan, to the cent and in every month: what the
// household has now, and what a usual month keeps for each month that passes (#346).
func TestAPlanThatChangesNothingIsTheForecast(t *testing.T) {
	below := 0
	for round := range uint64(60) {
		dice := rand.New(rand.NewPCG(346, round))
		opening, in, out := dice.Int64N(2_000_000)-500_000, dice.Int64N(600_000), 1+dice.Int64N(600_000)
		_, api := months(t, opening, in, out)
		// A plan has to have something in it: an amount that comes in and goes out again in the same month.
		amount, month := 1+dice.Int64N(900_000), day(4, 1).AddDate(0, dice.IntN(12), 0)
		add := draft("same", func(d *PlanDraft) {
			d.StartsWith, d.Amount, d.Monthly, d.Spends = StartHousehold, nil, nil, false
			d.Once = []Once{once("in", month, amount), once("out", month.AddDate(0, 0, 9), -amount)}
		})
		if _, err := api.AddPlan(t.Context(), add); err != nil {
			t.Fatal(err)
		}
		plan, year := must(api.Plan(t.Context(), "same"))(t), must(api.Year(t.Context(), ""))(t)
		if !slices.Equal(plan.Days, plan.Usual) || !slices.Equal(plan.Days, year.Usual) || plan.Compared == nil || *plan.Compared != (Compared{Way: Same, By: usd(0)}) {
			t.Errorf("round %d: the plan says\n%v\nthe usual pace\n%v\nand the year\n%v", round, plan.Days, plan.Usual, year.Usual)
		}
		have := opening + 3*(in-out)
		for i, d := range year.Usual {
			if want := have + int64(i+1)*(in-out); d.Amount != usd(want) {
				t.Errorf("round %d: after %d months %v, want %d", round, i+1, d.Amount, want)
			}
		}
		if len(year.Usual) != 12 {
			t.Errorf("round %d: %d months", round, len(year.Usual))
		}
		if year.End.Amount.IsNegative() {
			below++
		}
	}
	if below < 5 || below > 55 {
		t.Errorf("%d of 60 end below zero", below)
	}
}
