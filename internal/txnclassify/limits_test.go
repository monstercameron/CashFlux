// SPDX-License-Identifier: MIT

package txnclassify

import (
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestAbsMagnitudeAtTheLimits(t *testing.T) {
	for v, want := range map[int64]uint64{
		0: 0, 1: 1, -1: 1, -2799: 2799,
		math.MaxInt64: math.MaxInt64, -math.MaxInt64: math.MaxInt64, math.MinInt64: math.MaxInt64 + 1,
	} {
		if got := absMagnitude(v); got != want {
			t.Errorf("absMagnitude(%d) = %d, want %d", v, got, want)
		}
	}
}

// Two amounts are close when they differ by a tenth of the larger one at most, however large they are.
func TestPlausibleNearMagnitudeAtTheLimits(t *testing.T) {
	const tenth = math.MaxInt64 / 10
	for _, c := range []struct {
		a, b int64
		want bool
	}{
		{100, -90, true}, {100, -89, false}, {109, -99, true}, {109, -98, false}, {9, -9, true}, {9, -8, false}, {0, 0, false},
		{math.MaxInt64, -(math.MaxInt64 - tenth), true},
		{math.MaxInt64, -(math.MaxInt64 - tenth - 1), false},
		{math.MinInt64, math.MaxInt64, true},
		{math.MinInt64, math.MaxInt64 - 2*tenth - 2, false}, // a fifth
		{math.MinInt64, 1, false}, {math.MaxInt64, 0, false},
	} {
		if got := plausibleNearMagnitude(money.New(c.a, "USD"), money.New(c.b, "USD")); got != c.want {
			t.Errorf("%d and %d: got %v, want %v", c.a, c.b, got, c.want)
		}
	}
}
