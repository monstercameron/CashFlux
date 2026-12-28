// SPDX-License-Identifier: MIT

package payoff

import (
	"strconv"
	"testing"
)

// Debts that begin in different months, against CashFlux.PayoffStart.runFrom and target.
func TestPlansOfDebtsThatBeginInDifferentMonthsMatchTheProvedModel(t *testing.T) {
	ends, waiting := 0, 0
	vectors(t, "payoff-start.tsv", 25, func(v []int64) {
		strategy := Snowball
		if v[0] == 1 {
			strategy = Avalanche
		}
		var debts []Debt
		for i := range 4 {
			in := v[3+4*i:]
			debts = append(debts, Debt{ID: strconv.Itoa(i), Balance: in[0], AprPercent: float64(in[1]) / 100, MinPayment: in[2], Starts: int(in[3]), TakesExtra: v[2] == int64(i)})
		}
		plan, ok, err := BuildPlanChecked(debts, v[1], strategy)
		if err != nil || ok != (v[19] > 0) || int64(plan.Months) != v[19] || plan.TotalInterest != v[20] {
			t.Errorf("%v: %d months, interest %d, ends %v, %v", v, plan.Months, plan.TotalInterest, ok, err)
		}
		for i, d := range plan.Debts {
			ends++
			if d.Starts > 0 {
				waiting++
			}
			if int64(d.Starts+d.Month) != v[21+i] || len(d.Rows) != d.Month || d.Paid != debts[i].Balance+d.Interest {
				t.Errorf("%v: debt %d ends in month %d after %d of its own, with %d rows", v, i, d.Starts+d.Month, d.Month, len(d.Rows))
			}
		}
		sum, sumOK, err := PlanSummaryChecked(debts, v[1], strategy)
		if err != nil || sumOK != ok || sum.Months != plan.Months || sum.TotalInterest != plan.TotalInterest || sum.TotalPaid != plan.TotalPaid {
			t.Errorf("%v: the summary is %+v, %v, %v", v, sum, sumOK, err)
		}
	})
	if ends < 1000 || waiting < 500 {
		t.Errorf("only %d debts end, %d of them after waiting", ends, waiting)
	}
}
