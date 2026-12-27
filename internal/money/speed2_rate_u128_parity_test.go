// SPDX-License-Identifier: MIT

package money

import (
	"fmt"
	"math"
	"math/big"
	"math/rand/v2"
	"testing"
)

func refRateOfBig(r Rate, amount int64, mode RoundingMode) (int64, error) {
	if r.num == nil {
		result, err := roundQuotient(big.NewInt(0), big.NewInt(1), mode)
		if err != nil {
			return 0, fmt.Errorf("money: apply a rate to %d: %w", amount, err)
		}
		return result, nil
	}
	num := new(big.Int).Mul(big.NewInt(amount), r.num)
	result, err := roundQuotient(num, r.den, mode)
	if err != nil {
		return 0, fmt.Errorf("money: apply a rate to %d: %w", amount, err)
	}
	return result, nil
}

func u128ToBig(hi, lo uint64, neg bool) *big.Int {
	v := new(big.Int).SetUint64(hi)
	v.Lsh(v, 64)
	v.Or(v, new(big.Int).SetUint64(lo))
	if neg {
		v.Neg(v)
	}
	return v
}

func checkRateOfParity(t testing.TB, r Rate, amount int64, mode RoundingMode) {
	t.Helper()
	want, wantErr := refRateOfBig(r, amount, mode)
	got, gotErr := r.Of(amount, mode)
	if (gotErr == nil) != (wantErr == nil) || got != want {
		t.Fatalf("Rate(%v/%v).Of(%d, %d) = (%d, %v); ref = (%d, %v)", r.num, r.den, amount, mode, got, gotErr, want, wantErr)
	}
	if gotErr != nil && gotErr.Error() != wantErr.Error() {
		t.Fatalf("Rate(%v/%v).Of(%d, %d) err = %q; ref err = %q", r.num, r.den, amount, mode, gotErr.Error(), wantErr.Error())
	}
}

func TestRateOf128FixedAndEdgeCases(t *testing.T) {
	modes := []RoundingMode{
		RoundTowardZero, RoundAwayFromZero, RoundFloor,
		RoundCeiling, RoundHalfAwayFromZero, RoundHalfEven,
		RoundingMode(0), RoundingMode(99),
	}
	amounts := []int64{
		0, 1, -1, 2, -2, 3, -3, 100, -100, 750_000, -750_000,
		10_000_000_000, -10_000_000_000,
		math.MaxInt32, math.MinInt32,
		math.MaxInt64 - 1, math.MaxInt64,
		math.MinInt64 + 1, math.MinInt64,
	}

	// Real monthly growth rates produced by Growth(v).Root(12) (100-bit num/den).
	var rates []Rate
	for _, pct := range []float64{0.01, 0.5, 1, 3, 5, 6, 7, 10, 12, 25, 100, 500} {
		g, err := Growth(pct)
		if err != nil {
			t.Fatal(err)
		}
		m, err := g.Root(12)
		if err != nil {
			t.Fatal(err)
		}
		rates = append(rates, m)
		// Also negative monthly rate and (m - 1).
		negOne, _ := NewRate(-1, 1)
		rates = append(rates, m.Mul(negOne), m.Add(negOne))
	}

	// Targeted 128-bit edge fractions: exact halves, +/-1 beside half, Knuth qhat adjustments,
	// top-bit set (s=0), minimal dHi (s=63), 64-bit den with 128-bit num, and >128-bit fallback.
	makeRate := func(nHi, nLo uint64, nNeg bool, dHi, dLo uint64) Rate {
		return lowest(u128ToBig(nHi, nLo, nNeg), u128ToBig(dHi, dLo, false))
	}
	ten30 := powerOfTen(30)
	halfTen30 := new(big.Int).Rsh(ten30, 1)
	rates = append(rates,
		// Exact half and +/-1 beside half at 10^30 scale (even and odd quotients).
		lowest(new(big.Int).Add(ten30, halfTen30), ten30),
		lowest(new(big.Int).Add(new(big.Int).Add(ten30, halfTen30), big.NewInt(1)), ten30),
		lowest(new(big.Int).Sub(new(big.Int).Add(ten30, halfTen30), big.NewInt(1)), ten30),
		lowest(new(big.Int).Add(new(big.Int).Mul(big.NewInt(2), ten30), halfTen30), ten30),
		lowest(new(big.Int).Neg(new(big.Int).Add(ten30, halfTen30)), ten30),
		lowest(new(big.Int).Neg(new(big.Int).Add(new(big.Int).Mul(big.NewInt(2), ten30), halfTen30)), ten30),
		// s == 0 (top bit of dHi set) and s == 63 (dHi == 1).
		makeRate(1<<63, 1, false, 1<<63, 2),
		makeRate(1<<63, 1, true, 1<<63, 2),
		makeRate(math.MaxUint64, math.MaxUint64, false, math.MaxUint64, math.MaxUint64-1),
		makeRate(math.MaxUint64, math.MaxUint64-1, false, math.MaxUint64, math.MaxUint64),
		makeRate(1, 0, false, 1, 1),
		makeRate(1, 1, false, 1, 0),
		// Trigger u2 == dnHi and qhat adjustment by 1 and 2 (dHi = 1<<63, dLo = MaxUint64).
		makeRate(1<<63, 0, false, 1<<63, math.MaxUint64),
		makeRate(1<<63, 1, false, 1<<63, math.MaxUint64),
		// 128-bit num with 64-bit den (including den > MaxInt64).
		makeRate(1, 5, false, 0, math.MaxUint64),
		makeRate(1, 5, true, 0, math.MaxUint64),
		makeRate(0, math.MaxUint64, false, 0, math.MaxUint64-1),
		makeRate(10, 7, false, 0, 3),
		// >128-bit fallback (>2 uint64 words).
		lowest(new(big.Int).Add(powerOfTen(45), big.NewInt(1)), powerOfTen(45)),
	)

	for _, r := range rates {
		for _, a := range amounts {
			for _, mode := range modes {
				checkRateOfParity(t, r, a, mode)
			}
		}
	}
}

func TestRateOf128RandomParity(t *testing.T) {
	total := 500_000
	if testing.Short() {
		total = 50_000
	}
	modes := [6]RoundingMode{
		RoundTowardZero, RoundAwayFromZero, RoundFloor,
		RoundCeiling, RoundHalfAwayFromZero, RoundHalfEven,
	}
	rng := rand.New(rand.NewPCG(2026_12_27, 128_000))
	var prod, numBig, denBig, qBig, rBig, twiceR, absDen, one big.Int
	one.SetInt64(1)

	refEval := func(a int64, nHi, nLo uint64, nNeg bool, dHi, dLo uint64, mode RoundingMode) (int64, error) {
		if mode < RoundTowardZero || mode > RoundHalfEven {
			return 0, ErrRoundingMode
		}
		if dHi == 0 && dLo == 0 {
			return 0, ErrDivisionByZero
		}
		numBig.SetUint64(nHi)
		numBig.Lsh(&numBig, 64)
		rBig.SetUint64(nLo)
		numBig.Or(&numBig, &rBig)
		if nNeg {
			numBig.Neg(&numBig)
		}
		denBig.SetUint64(dHi)
		denBig.Lsh(&denBig, 64)
		rBig.SetUint64(dLo)
		denBig.Or(&denBig, &rBig)

		prod.SetInt64(a)
		prod.Mul(&prod, &numBig)
		qBig.QuoRem(&prod, &denBig, &rBig)
		if rBig.Sign() != 0 {
			sign := prod.Sign() * denBig.Sign()
			inc := false
			switch mode {
			case RoundAwayFromZero:
				inc = true
			case RoundFloor:
				inc = sign < 0
			case RoundCeiling:
				inc = sign > 0
			case RoundHalfAwayFromZero, RoundHalfEven:
				twiceR.Abs(&rBig)
				twiceR.Lsh(&twiceR, 1)
				absDen.Abs(&denBig)
				c := twiceR.Cmp(&absDen)
				inc = c > 0 || (c == 0 && (mode == RoundHalfAwayFromZero || qBig.Bit(0) != 0))
			}
			if inc {
				if sign > 0 {
					qBig.Add(&qBig, &one)
				} else {
					qBig.Sub(&qBig, &one)
				}
			}
		}
		if !qBig.IsInt64() {
			return 0, ErrOverflow
		}
		return qBig.Int64(), nil
	}

	for i := range total {
		mode := modes[i%6]
		var a int64
		var nHi, nLo, dHi, dLo uint64
		nNeg := rng.IntN(2) == 0

		switch i & 3 {
		case 0:
			// Full 128-bit random (exercises overflow, normalization, Knuth adjustments).
			a = int64(rng.Uint64())
			nHi, nLo = rng.Uint64(), rng.Uint64()
			dHi, dLo = rng.Uint64(), rng.Uint64()
			if dHi == 0 && dLo == 0 {
				dLo = 1
			}
		case 1:
			// Monthly growth scale (~10^30, ~100 bits) with realistic and extreme amounts.
			a = rng.Int64N(20_000_000_000) - 10_000_000_000
			dHi = 54210108624 // ~10^30 >> 64
			dLo = rng.Uint64()
			nHi = dHi + uint64(rng.IntN(1000))
			nLo = rng.Uint64()
		case 2:
			// Exact half and +/-1 beside half in 128-bit space (a = +/-1 or +/-2).
			dHi = rng.Uint64() & ((1 << 62) - 1)
			dLo = rng.Uint64() &^ 1 // even divisor so exact half exists
			if dHi == 0 && dLo == 0 {
				dLo = 2
			}
			// half = D / 2
			halfHi := dHi >> 1
			halfLo := (dHi << 63) | (dLo >> 1)
			// num = k*D + half + delta
			k := uint64(rng.IntN(5))
			nHi = k*dHi + halfHi
			nLo = k*dLo + halfLo
			if nLo < halfLo {
				nHi++
			}
			delta := rng.IntN(3) - 1
			if delta == 1 {
				nLo++
				if nLo == 0 {
					nHi++
				}
			} else if delta == -1 && (nHi != 0 || nLo != 0) {
				if nLo == 0 {
					nHi--
				}
				nLo--
			}
			a = 1
			if rng.IntN(2) == 0 {
				a = -1
			}
		case 3:
			// Knuth stress: dnHi = 1<<63, dnLo = MaxUint64, u2 close to dnHi.
			dHi = 1 << 63
			dLo = math.MaxUint64 - uint64(rng.IntN(4))
			nHi = (1 << 63) - uint64(rng.IntN(4))
			nLo = rng.Uint64()
			a = int64(rng.IntN(5) - 2)
			if a == 0 {
				a = math.MinInt64
			}
		}

		neg := (a < 0) != nNeg
		got, gotErr := mulDiv128(absU64(a), nHi, nLo, dHi, dLo, neg, mode)
		want, wantErr := refEval(a, nHi, nLo, nNeg, dHi, dLo, mode)
		if (gotErr == nil) != (wantErr == nil) || got != want {
			t.Fatalf("case %d: a=%d n=(%d,%d,neg=%v) d=(%d,%d) mode=%d: got=(%d,%v) want=(%d,%v)",
				i, a, nHi, nLo, nNeg, dHi, dLo, mode, got, gotErr, want, wantErr)
		}
	}
}

func FuzzRateOf128(f *testing.F) {
	f.Add(int64(750_000), uint64(54431000000), uint64(12345), false, uint64(54210108624), uint64(0), uint8(RoundHalfAwayFromZero))
	f.Add(int64(math.MinInt64), uint64(1<<63), uint64(0), true, uint64(1<<63), uint64(math.MaxUint64), uint8(RoundHalfEven))
	f.Add(int64(math.MaxInt64), uint64(1), uint64(0), false, uint64(1), uint64(0), uint8(RoundCeiling))
	f.Add(int64(-1), uint64(1), uint64(0), false, uint64(2), uint64(0), uint8(RoundHalfAwayFromZero))
	f.Fuzz(func(t *testing.T, a int64, nHi, nLo uint64, nNeg bool, dHi, dLo uint64, rawMode uint8) {
		if dHi == 0 && dLo == 0 {
			dLo = 1
		}
		mode := RoundingMode(rawMode % 8)
		r := lowest(u128ToBig(nHi, nLo, nNeg), u128ToBig(dHi, dLo, false))
		checkRateOfParity(t, r, a, mode)
	})
}

func BenchmarkRateOfMonthlyGrowth(b *testing.B) {
	g, err := Growth(5)
	if err != nil {
		b.Fatal(err)
	}
	monthly, err := g.Root(12)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("old/big.Int", func(b *testing.B) {
		b.ReportAllocs()
		var sink int64
		for b.Loop() {
			bal := int64(750_000)
			for range 360 {
				var err error
				bal, err = refRateOfBig(monthly, bal+100_000, RoundHalfAwayFromZero)
				if err != nil {
					b.Fatal(err)
				}
			}
			sink = bal
		}
		_ = sink
	})
	b.Run("new/u128", func(b *testing.B) {
		b.ReportAllocs()
		var sink int64
		for b.Loop() {
			bal := int64(750_000)
			for range 360 {
				var err error
				bal, err = monthly.Of(bal+100_000, RoundHalfAwayFromZero)
				if err != nil {
					b.Fatal(err)
				}
			}
			sink = bal
		}
		_ = sink
	})
}
