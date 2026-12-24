// SPDX-License-Identifier: MIT

package healthscore

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// anyone is a household with random figures, each of which may be missing.
func anyone(r *rand.Rand) Inputs {
	some := func() bool { return r.IntN(4) > 0 }
	in := Inputs{
		HasIncome: some(), SavingsRatePct: r.IntN(80) - 30, HasLiquidData: some(), EmergencyMonths: float64(r.IntN(90)) / 10,
		HasLiabilities: some(), ObligationRatioPct: r.IntN(70), HasBudgets: some(), BudgetAdherencePct: r.IntN(101),
		HasCredit: some(), AggUtilizationPct: r.IntN(130), HasNWTrend: some(), NWTrendPct: float64(r.IntN(400)-200) / 10,
	}
	in.Overspent = in.SavingsRatePct < 0
	return in
}

// Getting better at one thing never lowers the score, whichever things count for a household.
func TestImprovingOneFactorNeverLowersTheScore(t *testing.T) {
	better := []func(*Inputs, *rand.Rand){
		func(in *Inputs, r *rand.Rand) {
			in.SavingsRatePct += 1 + r.IntN(30)
			in.Overspent = in.SavingsRatePct < 0
		},
		func(in *Inputs, r *rand.Rand) { in.EmergencyMonths += float64(1+r.IntN(30)) / 10 },
		func(in *Inputs, r *rand.Rand) { in.ObligationRatioPct = max(0, in.ObligationRatioPct-1-r.IntN(30)) },
		func(in *Inputs, _ *rand.Rand) { in.HasLiabilities = false },
		func(in *Inputs, r *rand.Rand) { in.BudgetAdherencePct = min(100, in.BudgetAdherencePct+1+r.IntN(30)) },
		func(in *Inputs, r *rand.Rand) { in.AggUtilizationPct = max(0, in.AggUtilizationPct-1-r.IntN(30)) },
		func(in *Inputs, r *rand.Rand) { in.NWTrendPct += float64(1+r.IntN(100)) / 10 },
	}
	r := rand.New(rand.NewPCG(376, 1))
	raised := make([]int, len(better))
	for range 100_000 {
		was := anyone(r)
		i, is := r.IntN(len(better)), was
		better[i](&is, r)
		before, after := Evaluate(was), Evaluate(is)
		if after.Score < before.Score || after.Score < 0 || after.Score > 100 {
			t.Fatalf("%d after\n%+v\nand %d after\n%+v", before.Score, was, after.Score, is)
		}
		if after.Score > before.Score {
			raised[i]++
		}
	}
	if slices.Min(raised) < 100 {
		t.Errorf("each has to raise the score now and then: %v", raised)
	}
}

// What does not count for a household does not move its score, whatever stands there. It is the average of the
// others, so it is never below the worst of them.
func TestWhatDoesNotCountChangesNothing(t *testing.T) {
	r := rand.New(rand.NewPCG(376, 2))
	for range 100_000 {
		in, other := anyone(r), anyone(r)
		same := in
		if !in.HasIncome {
			same.SavingsRatePct, same.Overspent, same.ObligationRatioPct, same.HasLiabilities = other.SavingsRatePct, other.Overspent, other.ObligationRatioPct, other.HasLiabilities
		}
		if !in.HasLiquidData {
			same.EmergencyMonths = other.EmergencyMonths
		}
		if !in.HasBudgets {
			same.BudgetAdherencePct = other.BudgetAdherencePct
		}
		if !in.HasCredit {
			same.AggUtilizationPct = other.AggUtilizationPct
		}
		if !in.HasNWTrend {
			same.NWTrendPct = other.NWTrendPct
		}
		got, changed := Evaluate(in), Evaluate(same)
		if got.Score != changed.Score || got.ApplicableCount != changed.ApplicableCount {
			t.Fatalf("%d after\n%+v\nand %d after\n%+v", got.Score, in, changed.Score, same)
		}
		if got.Band == BandNoData {
			continue
		}
		worst, best := 100, 0
		for _, f := range got.Factors {
			if f.Applicable {
				worst, best = min(worst, f.Score), max(best, f.Score)
			}
		}
		if got.NegativeCashFlow {
			worst = max(0, worst-negativeCashFlowPenalty)
		}
		if got.Score < worst || got.Score > best {
			t.Fatalf("%d is not between %d and %d: %+v", got.Score, worst, best, in)
		}
	}
}
