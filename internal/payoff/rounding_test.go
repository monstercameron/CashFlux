// SPDX-License-Identifier: MIT

package payoff

import (
	"math"
	"testing"
)

// The sums of (1+r)^k are worked out apart from the code: 72 and 33 months at 7.4%, 360 at 3.875%.
func TestRoundingAtMost(t *testing.T) {
	for _, c := range []struct {
		apr    float64
		months int
		want   int64
	}{
		{7.4, 72, 90}, {7.4, 33, 36}, {3.875, 360, 678}, {0, 360, 360}, {-3, 12, 12}, {12, 2, 2}, {5, 0, 0},
		{1000, 1200, math.MaxInt64},
	} {
		if got, err := RoundingAtMost(c.apr, c.months); got != c.want || err != nil {
			t.Errorf("%v%% for %d months: %d, %v; want %d", c.apr, c.months, got, err, c.want)
		}
	}
	if _, err := RoundingAtMost(math.NaN(), 12); err == nil {
		t.Error("a rate that is no number was taken")
	}
}

// A loan whose payment is rounded to the cent ends with its term in the plan for all debts as well, and
// costs there what it costs by itself.
func TestATermEndsInThePlan(t *testing.T) {
	loan := Debt{ID: "car", Name: "Car loan", Balance: 24000_00, AprPercent: 7.4, MinPayment: 413_80, Term: 72}
	plan, ok, err := BuildPlanChecked([]Debt{loan}, 0, Avalanche)
	if err != nil || !ok || plan.Months != 72 || plan.TotalInterest != 5793_74 || plan.Debts[0].Rows[71].Paid != 413_94 {
		t.Fatalf("%d months, interest %d, %v", plan.Months, plan.TotalInterest, err)
	}
	loan.Term = 0
	if without, _, _ := BuildPlanChecked([]Debt{loan}, 0, Avalanche); without.Months != 73 {
		t.Errorf("without its term it takes %d months", without.Months)
	}
	// The other debt gets its minimum in the month the term ends, and not a cent less.
	loan.Term = 72
	card := Debt{ID: "card", Name: "Card", Balance: 50000_00, AprPercent: 3, MinPayment: 200_00}
	both, ok, err := BuildPlanChecked([]Debt{loan, card}, 0, Avalanche)
	if err != nil || !ok || both.Debts[0].Month != 72 {
		t.Fatalf("%+v, %v", both.Order, err)
	}
	if paid := both.Debts[1].Rows[71].Paid; paid != 200_00 {
		t.Errorf("the card gets %d", paid)
	}
	if next := both.Debts[1].Rows[72].Paid; next != 613_80 {
		t.Errorf("after that it gets %d", next)
	}
	// With more money the loan is gone before its term, and nothing else changes.
	faster, ok, err := BuildPlanChecked([]Debt{loan}, 100_00, Avalanche)
	loan.Term = 0
	same, _, _ := BuildPlanChecked([]Debt{loan}, 100_00, Avalanche)
	if err != nil || !ok || faster.Months >= 72 || faster.Months != same.Months || faster.TotalInterest != same.TotalInterest {
		t.Errorf("%d months and %d, %v", faster.Months, same.Months, err)
	}
	// All of a debt is due when its term ends in the first month.
	once, ok, err := BuildPlanChecked([]Debt{{Balance: 1000_00, MinPayment: 1, Term: 1}}, 0, Snowball)
	if err != nil || !ok || once.Months != 1 || once.TotalPaid != 1000_00 {
		t.Errorf("%+v, %v", once, err)
	}
}
