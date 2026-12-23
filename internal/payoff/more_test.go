// SPDX-License-Identifier: MIT

package payoff

import (
	"math/rand/v2"
	"strconv"
	"testing"
)

// randomDebts are one to four debts with an extra. Small and large ones, with and without interest, each
// with a minimum that pays more than its interest, rounded up, and at
// least a five-hundredth of the debt, so that every plan ends within the hundred years of MaxPaymentMonths.
func randomDebts(r *rand.Rand) (debts []Debt, extra int64) {
	for i := range 1 + r.IntN(4) {
		balance, rate := 1+r.Int64N(3000), r.Int64N(3500)
		if r.IntN(2) == 0 {
			balance = 1 + r.Int64N(1_000_000)
		}
		if r.IntN(4) == 0 {
			rate = 0
		}
		least := balance*rate/120000 + 2 + balance/500 + r.Int64N(max(2, balance/10))
		debts = append(debts, Debt{ID: strconv.Itoa(i), Balance: balance, AprPercent: float64(rate) / 100, MinPayment: least, Ahead: r.Int64N(2) * r.Int64N(least+1)})
	}
	return debts, r.Int64N(2) * r.Int64N(20_000)
}

// Paying more never makes a plan longer, whatever the order.
func TestPayingMoreNeverTakesLonger(t *testing.T) {
	r := rand.New(rand.NewPCG(334, 3))
	for range 20_000 {
		debts, extra := randomDebts(r)
		more := extra + 1 + r.Int64N([]int64{1, 100, 20_000}[r.IntN(3)])
		for _, by := range []Strategy{Avalanche, Snowball} {
			before, ends := BuildPlan(debts, extra, by)
			after, still := BuildPlan(debts, more, by)
			if !ends || !still || after.Months > before.Months {
				t.Fatalf("%+v, %v: %d extra takes %d months (%v), %d takes %d (%v)", debts, by, extra, before.Months, ends, more, after.Months, still)
			}
		}
	}
}
