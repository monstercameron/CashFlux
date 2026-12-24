// SPDX-License-Identifier: MIT

package money

import (
	"fmt"
	"math"
	"math/big"
	"math/rand/v2"
	"testing"
)

// refMulDiv is the original big.Int MulDiv implementation kept verbatim as the parity reference.
func refMulDiv(a, num, den int64, mode RoundingMode) (int64, error) {
	var product, multiplier, divisor big.Int
	product.SetInt64(a)
	multiplier.SetInt64(num)
	product.Mul(&product, &multiplier)
	divisor.SetInt64(den)
	result, err := roundQuotient(&product, &divisor, mode)
	if err != nil {
		return 0, fmt.Errorf("money: multiply %d by %d / %d: %w", a, num, den, err)
	}
	return result, nil
}

// bigRefScratch reuses big.Int buffers so 50M random parity checks run quickly in one invocation.
type bigRefScratch struct {
	product, mult, div, q, r, twiceR, absDen, one big.Int
}

func newBigRefScratch() *bigRefScratch {
	s := &bigRefScratch{}
	s.one.SetInt64(1)
	return s
}

func (s *bigRefScratch) eval(a, num, den int64, mode RoundingMode) (int64, error) {
	if mode < RoundTowardZero || mode > RoundHalfEven {
		return 0, ErrRoundingMode
	}
	if den == 0 {
		return 0, ErrDivisionByZero
	}
	s.product.SetInt64(a)
	s.mult.SetInt64(num)
	s.product.Mul(&s.product, &s.mult)
	s.div.SetInt64(den)
	s.q.QuoRem(&s.product, &s.div, &s.r)
	if s.r.Sign() != 0 {
		sign := s.product.Sign() * s.div.Sign()
		inc := false
		switch mode {
		case RoundAwayFromZero:
			inc = true
		case RoundFloor:
			inc = sign < 0
		case RoundCeiling:
			inc = sign > 0
		case RoundHalfAwayFromZero, RoundHalfEven:
			s.twiceR.Abs(&s.r)
			s.twiceR.Lsh(&s.twiceR, 1)
			s.absDen.Abs(&s.div)
			c := s.twiceR.Cmp(&s.absDen)
			inc = c > 0 || (c == 0 && (mode == RoundHalfAwayFromZero || s.q.Bit(0) != 0))
		}
		if inc {
			if sign > 0 {
				s.q.Add(&s.q, &s.one)
			} else {
				s.q.Sub(&s.q, &s.one)
			}
		}
	}
	if !s.q.IsInt64() {
		return 0, ErrOverflow
	}
	return s.q.Int64(), nil
}

func checkOneMulDiv(t testing.TB, a, num, den int64, mode RoundingMode, checkRate bool) {
	t.Helper()
	want, wantErr := refMulDiv(a, num, den, mode)
	got, gotErr := MulDiv(a, num, den, mode)
	if (gotErr == nil) != (wantErr == nil) || got != want {
		t.Fatalf("MulDiv(%d, %d, %d, %d) = (%d, %v); ref = (%d, %v)", a, num, den, mode, got, gotErr, want, wantErr)
	}
	if gotErr != nil && gotErr.Error() != wantErr.Error() {
		t.Fatalf("MulDiv(%d, %d, %d, %d) err = %q; ref err = %q", a, num, den, mode, gotErr.Error(), wantErr.Error())
	}
	if checkRate && den != 0 && num != math.MinInt64 && den != math.MinInt64 {
		r, err := NewRate(num, den)
		if err != nil {
			t.Fatal(err)
		}
		var product, multiplier, divisor big.Int
		product.SetInt64(a)
		multiplier.SetInt64(num)
		product.Mul(&product, &multiplier)
		divisor.SetInt64(den)
		wantR, wantRErr := roundQuotient(&product, &divisor, mode)
		if wantRErr != nil {
			wantRErr = fmt.Errorf("money: apply a rate to %d: %w", a, wantRErr)
		}
		gotR, gotRErr := r.Of(a, mode)
		if (gotRErr == nil) != (wantRErr == nil) || gotR != wantR {
			t.Fatalf("Rate(%d/%d).Of(%d, %d) = (%d, %v); ref = (%d, %v)", num, den, a, mode, gotR, gotRErr, wantR, wantRErr)
		}
		if gotRErr != nil && gotRErr.Error() != wantRErr.Error() {
			t.Fatalf("Rate(%d/%d).Of(%d, %d) err = %q; ref err = %q", num, den, a, mode, gotRErr.Error(), wantRErr.Error())
		}
	}
}

func TestMulDivAndRateOfFastPathFixedCases(t *testing.T) {
	modes := []RoundingMode{
		RoundTowardZero, RoundAwayFromZero, RoundFloor,
		RoundCeiling, RoundHalfAwayFromZero, RoundHalfEven,
		RoundingMode(0), RoundingMode(99),
	}
	vals := []int64{
		0, 1, -1, 2, -2, 3, -3, 5, -5, 12, -12,
		2499, -2499, 120000, -120000,
		math.MaxInt32, math.MinInt32,
		math.MaxInt64 - 1, math.MaxInt64,
		math.MinInt64 + 1, math.MinInt64,
	}
	dens := []int64{0, 1, -1, 2, -2, 4, -4, 120000, -120000, math.MaxInt64, math.MinInt64}
	for _, mode := range modes {
		for _, a := range vals {
			for _, num := range []int64{0, 1, -1, 2, -2, 3, -3, 2499, -2499, math.MaxInt64, math.MinInt64} {
				for _, den := range dens {
					checkOneMulDiv(t, a, num, den, mode, true)
				}
			}
		}
	}
	// Exact halves and one unit beside the half on both sides of zero (including even & odd quotients).
	exactHalves := [][3]int64{
		{1, 1, 2}, {3, 1, 2}, {5, 1, 2}, {1, 2, 2}, {1, 3, 2}, {1, 4, 2},
		{1, 1, 4}, {1, 2, 4}, {1, 3, 4}, {1, 5, 4}, {1, 6, 4}, {1, 7, 4},
		{1, 119999, 240000}, {1, 120000, 240000}, {1, 120001, 240000},
		{1, math.MaxInt64, 2}, {3, math.MaxInt64, 2},
		{1, math.MaxInt64 - 1, math.MaxInt64 - 1},
		{1, math.MaxInt64 / 2, math.MaxInt64},
		{1, math.MaxInt64/2 + 1, math.MaxInt64},
		{1, math.MaxInt64/2 + 2, math.MaxInt64},
		{math.MaxInt64, 1, 2}, {math.MinInt64, 1, 2},
		{math.MinInt64, 1, math.MaxInt64}, {math.MaxInt64, 1, math.MaxInt64},
		// Near-overflow and overflow boundaries: MaxInt64, MaxInt64+1, MinInt64, MinInt64-1, q==MaxUint64.
		{math.MaxInt64, 1, 1}, {math.MaxInt64, 2, 2},
		{math.MaxInt64, 3, 2}, {math.MinInt64, -1, 1},
		{math.MaxInt64, -1, 1}, {math.MinInt64, 1, 1},
		{math.MinInt64, 2, 2}, {math.MinInt64, 3, 2},
		{math.MaxInt64, math.MaxInt64, math.MaxInt64},
		{math.MaxInt64, math.MaxInt64, 1},
		{math.MinInt64, math.MinInt64, math.MinInt64},
		{math.MinInt64, math.MinInt64, 1},
		{math.MaxInt64, math.MaxInt64, 2},
		{math.MaxInt64, math.MaxInt64, math.MaxInt64/2 + 1},
	}
	for _, mode := range modes[:6] {
		for _, tc := range exactHalves {
			for _, sa := range []int64{1, -1} {
				for _, sn := range []int64{1, -1} {
					for _, sd := range []int64{1, -1} {
						a, num, den := tc[0], tc[1], tc[2]
						if sa < 0 && a != math.MinInt64 {
							a = -a
						}
						if sn < 0 && num != math.MinInt64 {
							num = -num
						}
						if sd < 0 && den != math.MinInt64 {
							den = -den
						}
						checkOneMulDiv(t, a, num, den, mode, true)
					}
				}
			}
		}
	}
	// Verify bigRefScratch agrees with unmodified roundQuotient on a sample of edges.
	scratch := newBigRefScratch()
	for _, mode := range modes {
		for _, tc := range exactHalves[:12] {
			want, wantErr := refMulDiv(tc[0], tc[1], tc[2], mode)
			got, gotErr := scratch.eval(tc[0], tc[1], tc[2], mode)
			if (gotErr == nil) != (wantErr == nil) || got != want {
				t.Fatalf("scratch mismatch (%d,%d,%d,%d): got=(%d,%v) want=(%d,%v)", tc[0], tc[1], tc[2], mode, got, gotErr, want, wantErr)
			}
		}
	}
}

func FuzzMulDivAndRateOf(f *testing.F) {
	seeds := [][4]int64{
		{0, 0, 0, int64(RoundHalfAwayFromZero)},
		{1, 1, 2, int64(RoundHalfAwayFromZero)},
		{-1, 1, 2, int64(RoundHalfEven)},
		{math.MinInt64, math.MinInt64, math.MinInt64, int64(RoundTowardZero)},
		{math.MinInt64, -1, 1, int64(RoundFloor)},
		{math.MaxInt64, math.MaxInt64, 1, int64(RoundCeiling)},
		{1, math.MaxInt64/2 + 1, math.MaxInt64, int64(RoundHalfAwayFromZero)},
		{math.MinInt64, 1, 2, int64(RoundAwayFromZero)},
		{123456, 2499, 120000, int64(RoundHalfAwayFromZero)},
		{1, 1, 1, 0},
	}
	for _, s := range seeds {
		f.Add(s[0], s[1], s[2], uint8(s[3]))
	}
	f.Fuzz(func(t *testing.T, a, num, den int64, rawMode uint8) {
		mode := RoundingMode(rawMode % 8)
		checkOneMulDiv(t, a, num, den, mode, true)
	})
}

func TestMulDiv50MRandomCases(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping 50M random MulDiv parity sweep under -short")
	}
	const totalCases = 50_000_000
	modes := [6]RoundingMode{
		RoundTowardZero, RoundAwayFromZero, RoundFloor,
		RoundCeiling, RoundHalfAwayFromZero, RoundHalfEven,
	}
	rng := rand.New(rand.NewPCG(2026_12_24, 50_000_000))
	scratch := newBigRefScratch()

	for i := range totalCases {
		mode := modes[i%6]
		var a, num, den int64
		switch i & 3 {
		case 0:
			// Full int64 domain (exercises hi >= ud, overflow, MinInt64, MaxInt64, both signs).
			a = int64(rng.Uint64())
			num = int64(rng.Uint64())
			den = int64(rng.Uint64())
		case 1:
			// Realistic money x rate domain with both signs.
			a = rng.Int64N(2_000_000_000) - 1_000_000_000
			num = rng.Int64N(200_000) - 100_000
			den = rng.Int64N(240_000) - 120_000
			if den == 0 {
				den = 1
			}
		case 2:
			// Constructed exact-half and +/-1-beside-half cases on both sides of zero.
			d := rng.Int64N(1_000_000) + 1
			if rng.IntN(2) == 0 {
				d = -d
			}
			half := d / 2
			delta := rng.Int64N(3) - 1 // -1, 0, +1
			q := rng.Int64N(2001) - 1000
			a = 1
			num = q*d + half + delta
			den = d
		case 3:
			// Near-int64-boundary divisors and large quotients.
			a = int64(rng.Int32())
			num = math.MaxInt64 - rng.Int64N(1000)
			if rng.IntN(2) == 0 {
				num = -num
			}
			den = int64(rng.Uint64())
		}
		got, gotOK, gotErr := mulDivFast(a, num, den, mode)
		if !gotOK {
			// Verify fallback path (hi >= ud) through full MulDiv against reference.
			want, wantErr := scratch.eval(a, num, den, mode)
			fullGot, fullErr := MulDiv(a, num, den, mode)
			if (fullErr == nil) != (wantErr == nil) || fullGot != want {
				t.Fatalf("case %d fallback (%d, %d, %d, %d): got=(%d,%v) want=(%d,%v)", i, a, num, den, mode, fullGot, fullErr, want, wantErr)
			}
			continue
		}
		want, wantErr := scratch.eval(a, num, den, mode)
		if (gotErr == nil) != (wantErr == nil) || got != want {
			t.Fatalf("case %d fast (%d, %d, %d, %d): got=(%d,%v) want=(%d,%v)", i, a, num, den, mode, got, gotErr, want, wantErr)
		}
	}
	t.Logf("verified %d random MulDiv cases against big.Int reference (0 mismatches)", totalCases)
}
