// SPDX-License-Identifier: MIT

package payoff

import (
	"strconv"
	"testing"
)

// Rates that begin with a later payment, against Amortize.payLater and PayoffPlan.runLater.
func TestLaterRatesMatchTheProvedModel(t *testing.T) {
	vectors(t, "amortize-later.tsv", 13, func(v []int64) {
		compare(t, Loan{Balance: v[0], APRPercent: float64(v[1]) / 100, Term: int(v[2]), Payment: v[3], Extra: v[4], Later: []RateStep{
			{Payment: int(v[5]), APRPercent: float64(v[6]) / 100}, {Payment: int(v[7]), APRPercent: float64(v[8]) / 100}}}, v[9:])
	})
}

func TestPlansWithLaterRatesMatchTheProvedModel(t *testing.T) {
	vectors(t, "payoff-plan-later.tsv", 24, func(v []int64) {
		strategy := Snowball
		if v[0] == 1 {
			strategy = Avalanche
		}
		var debts []Debt
		for i := range 4 {
			in := v[2+5*i:]
			d := Debt{ID: strconv.Itoa(i), Balance: in[0], AprPercent: float64(in[1]) / 100, MinPayment: in[2]}
			if in[3] > 0 {
				d.Later = []RateStep{{Payment: int(in[3]), APRPercent: float64(in[4]) / 100}}
			}
			debts = append(debts, d)
		}
		plan, ok, err := BuildPlanChecked(debts, v[1], strategy)
		if err != nil || ok != (v[22] > 0) || int64(plan.Months) != v[22] || plan.TotalInterest != v[23] {
			t.Errorf("%v: %d months, interest %d, ends %v, %v", v, plan.Months, plan.TotalInterest, ok, err)
		}
		sum, sumOK, err := PlanSummaryChecked(debts, v[1], strategy)
		if err != nil || sumOK != ok || sum.Months != plan.Months || sum.TotalInterest != plan.TotalInterest || sum.TotalPaid != plan.TotalPaid {
			t.Errorf("%v: the summary is %+v, %v, %v", v, sum, sumOK, err)
		}
	})
}
