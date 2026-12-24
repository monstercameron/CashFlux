// SPDX-License-Identifier: MIT

package money

import (
	"math"
	"math/rand/v2"
	"testing"
)

func TestMulParityWithMulDiv(t *testing.T) {
	edges := []int64{
		0, 1, -1, 2, -2, 3, -3,
		math.MaxInt32, math.MinInt32,
		math.MaxInt32 + 1, math.MinInt32 - 1,
		1<<32 - 1, -(1<<32 - 1), 1 << 32, -(1 << 32),
		math.MaxInt64 / 2, math.MinInt64 / 2,
		math.MaxInt64/2 + 1, math.MinInt64/2 - 1,
		math.MaxInt64 - 1, math.MaxInt64,
		math.MinInt64 + 1, math.MinInt64,
	}
	check := func(a, b int64) {
		t.Helper()
		got, gotErr := Mul(a, b)
		want, wantErr := MulDiv(a, b, 1, RoundTowardZero)
		if (gotErr == nil) != (wantErr == nil) || got != want {
			t.Fatalf("Mul(%d, %d) = (%d, %v); MulDiv = (%d, %v)", a, b, got, gotErr, want, wantErr)
		}
		if gotErr != nil && gotErr.Error() != wantErr.Error() {
			t.Fatalf("Mul(%d, %d) err = %q; MulDiv err = %q", a, b, gotErr.Error(), wantErr.Error())
		}
	}
	for _, a := range edges {
		for _, b := range edges {
			check(a, b)
		}
	}
	rng := rand.New(rand.NewPCG(42, 99))
	for range 5000 {
		a := int64(rng.Uint64())
		b := int64(rng.Uint64())
		check(a, b)
		// Also bias toward non-overflowing magnitudes.
		check(int64(rng.Int32()), int64(rng.Int32()))
		check(int64(rng.Int32()), -int64(rng.Int32()))
		check(a, rng.Int64N(5)-2)
	}
}
