// SPDX-License-Identifier: MIT

package inflation

import (
	"math/big"
	"math/rand/v2"
	"testing"
)

// An amount in today's money, with the same prices put back on it, is the original amount. It is rounded once,
// to the nearest cent of today, so it is off by half of what such a cent becomes at most (#346).
func TestTodaysMoneyAndBack(t *testing.T) {
	r := rand.New(rand.NewPCG(346, 2))
	rounded := 0
	for range 5_000 {
		amount, basisPoints, years := r.Int64N(2_000_000_000)-1_000_000_000, r.Int64N(1_500)-300, r.IntN(41)
		today, err := InToday(amount, float64(basisPoints)/100, years*12) // float: a percentage with two decimals
		if err != nil {
			t.Fatal(err)
		}
		prices := big.NewRat(1, 1)
		for range years {
			prices.Mul(prices, big.NewRat(10_000+basisPoints, 10_000))
		}
		off := new(big.Rat).Mul(new(big.Rat).SetInt64(today), prices)
		off.Abs(off.Sub(off, new(big.Rat).SetInt64(amount)))
		if off.Cmp(new(big.Rat).Mul(prices, big.NewRat(1, 2))) > 0 {
			t.Fatalf("%d in %d years at %d basis points is %d today, and that is %s off", amount, years, basisPoints, today, off.FloatString(3))
		}
		if off.Sign() > 0 {
			rounded++
		}
	}
	if rounded < 1_000 {
		t.Errorf("only %d were rounded", rounded)
	}
}
