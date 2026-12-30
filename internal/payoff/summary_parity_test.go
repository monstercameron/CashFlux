// SPDX-License-Identifier: MIT

package payoff

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

// referenceBuildPlan runs the original full 1,200-month simulation without early divergence exit,
// used as an oracle to verify ClearsChecked, PlanSummaryChecked, and BuildPlanChecked.
func referenceBuildPlan(debts []Debt, extra int64, strategy Strategy) (Plan, bool, error) {
	if extra < 0 {
		return Plan{}, false, nil
	}
	r, err := newRun(debts, extra, strategy)
	if err != nil {
		return Plan{}, false, err
	}
	if len(r.active) == 0 {
		return Plan{}, true, nil
	}
	if r.budget <= 0 {
		return Plan{}, false, nil
	}
	var plan Plan
	for r.month < MaxPaymentMonths && r.owed > 0 {
		cleared, err := r.next()
		if err != nil && r.month == 1 {
			return Plan{}, false, err
		}
		if err != nil {
			return Plan{}, false, nil
		}
		for _, name := range cleared {
			plan.Order = append(plan.Order, name)
			plan.ClearedMonths = append(plan.ClearedMonths, r.month)
		}
		plan.Months = r.month
		plan.Schedule = append(plan.Schedule, r.owed)
	}
	if r.owed > 0 {
		return Plan{}, false, nil
	}
	for _, d := range r.active {
		if plan.TotalInterest, err = money.Add(plan.TotalInterest, d.outcome.Interest); err != nil {
			return Plan{}, false, err
		}
		if plan.TotalPaid, err = money.Add(plan.TotalPaid, d.outcome.Paid); err != nil {
			return Plan{}, false, err
		}
		plan.Debts = append(plan.Debts, d.outcome)
	}
	return plan, true, nil
}

func TestClearsAndSummaryParityRandomPortfolios(t *testing.T) {
	rng := rand.New(rand.NewPCG(42, 99))
	for tc := range 300 {
		n := 1 + rng.IntN(5)
		debts := make([]Debt, n)
		for i := range n {
			bal := int64(rng.IntN(400_000)) * 10
			if rng.IntN(8) == 0 {
				bal = 0
			}
			apr := float64(rng.IntN(3200)) / 100.0
			if rng.IntN(6) == 0 {
				apr = 0
			}
			minPay := int64(rng.IntN(15_000)) * 10
			var ahead int64
			if rng.IntN(4) == 0 {
				ahead = int64(rng.IntN(5_000)) * 10
			}
			var term int
			if rng.IntN(5) == 0 {
				term = 1 + rng.IntN(60)
			}
			debts[i] = Debt{
				ID: string(rune('a' + i)), Name: string(rune('A' + i)),
				Balance: bal, AprPercent: apr, MinPayment: minPay, Ahead: ahead, Term: term,
			}
		}
		extra := int64(rng.IntN(80_000))
		if tc%15 == 0 {
			extra = -100
		}
		for _, strat := range []Strategy{Avalanche, Snowball} {
			wantPlan, wantOK, wantErr := referenceBuildPlan(debts, extra, strat)
			gotPlan, gotOK, gotErr := BuildPlanChecked(debts, extra, strat)
			if (gotErr != nil) != (wantErr != nil) || gotOK != wantOK {
				t.Fatalf("case %d strat %d: BuildPlanChecked ok=%v err=%v, want ok=%v err=%v", tc, strat, gotOK, gotErr, wantOK, wantErr)
			}
			if gotOK && (gotPlan.Months != wantPlan.Months || gotPlan.TotalInterest != wantPlan.TotalInterest || gotPlan.TotalPaid != wantPlan.TotalPaid || !slices.Equal(gotPlan.Schedule, wantPlan.Schedule)) {
				t.Fatalf("case %d strat %d: BuildPlanChecked mismatch", tc, strat)
			}
			clears, cErr := ClearsChecked(debts, extra, strat)
			if (cErr != nil) != (wantErr != nil) || clears != wantOK {
				t.Fatalf("case %d strat %d: ClearsChecked=(%v,%v) want (%v,%v)", tc, strat, clears, cErr, wantOK, wantErr)
			}
			sum, sOK, sErr := PlanSummaryChecked(debts, extra, strat)
			if (sErr != nil) != (wantErr != nil) || sOK != wantOK {
				t.Fatalf("case %d strat %d: PlanSummaryChecked=(%v,%v) want (%v,%v)", tc, strat, sOK, sErr, wantOK, wantErr)
			}
			if sOK {
				if sum.Months != wantPlan.Months || sum.TotalInterest != wantPlan.TotalInterest || sum.TotalPaid != wantPlan.TotalPaid {
					t.Fatalf("case %d strat %d: summary (%+v) != plan (%d,%d,%d)", tc, strat, sum, wantPlan.Months, wantPlan.TotalInterest, wantPlan.TotalPaid)
				}
				if len(sum.DebtMonths) != len(wantPlan.Debts) {
					t.Fatalf("case %d strat %d: len(DebtMonths)=%d != %d", tc, strat, len(sum.DebtMonths), len(wantPlan.Debts))
				}
				for i, d := range wantPlan.Debts {
					if sum.DebtMonths[i] != d.Month {
						t.Fatalf("case %d strat %d debt %d: month %d != %d", tc, strat, i, sum.DebtMonths[i], d.Month)
					}
				}
			}
		}
	}
	// Verify error propagation (NaN rate, first-month overflow) matches BuildPlanChecked.
	nanDebt := []Debt{{ID: "x", Name: "X", Balance: 1000, AprPercent: math.NaN(), MinPayment: 100}}
	if _, err := ClearsChecked(nanDebt, 0, Avalanche); err == nil {
		t.Fatal("expected error for NaN APR")
	}
	hugeDebt := []Debt{{ID: "x", Name: "X", Balance: math.MaxInt64 - 10, AprPercent: 24, MinPayment: 100}}
	if _, err := ClearsChecked(hugeDebt, 0, Avalanche); err == nil {
		t.Fatal("expected error for first-month overflow")
	}
}

func BenchmarkPayoffClearsVsBuildPlan(b *testing.B) {
	debts := []Debt{
		{ID: "car-m", Name: "Car M", Balance: 38000_00, AprPercent: 7.4, MinPayment: 620_00, Term: 72},
		{ID: "car-p", Name: "Car P", Balance: 26000_00, AprPercent: 6.9, MinPayment: 480_00, Term: 60},
		{ID: "sloan", Name: "Student", Balance: 38000_00, AprPercent: 5.5, MinPayment: 320_00, Term: 120},
		{ID: "card", Name: "Card", Balance: 55000_00, AprPercent: 24.99, MinPayment: 220_00},
	}
	b.Run("BuildPlanChecked_nonclearing", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			_, ok, err := BuildPlanChecked(debts, 0, Avalanche)
			if err != nil || ok {
				b.Fatalf("unexpected ok=%v err=%v", ok, err)
			}
		}
	})
	b.Run("ClearsChecked_nonclearing", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			ok, err := ClearsChecked(debts, 0, Avalanche)
			if err != nil || ok {
				b.Fatalf("unexpected ok=%v err=%v", ok, err)
			}
		}
	})
	b.Run("BuildPlanChecked_clearing", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			_, ok, err := BuildPlanChecked(debts, 2000_00, Avalanche)
			if err != nil || !ok {
				b.Fatalf("unexpected ok=%v err=%v", ok, err)
			}
		}
	})
	b.Run("PlanSummaryChecked_clearing", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			_, ok, err := PlanSummaryChecked(debts, 2000_00, Avalanche)
			if err != nil || !ok {
				b.Fatalf("unexpected ok=%v err=%v", ok, err)
			}
		}
	})
}
