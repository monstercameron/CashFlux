// SPDX-License-Identifier: MIT

package money

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"math/bits"
)

// ErrDivisionByZero is returned when a divisor is zero.
var ErrDivisionByZero = errors.New("money: division by zero")

// ErrRoundingMode is returned for an unsupported rounding mode.
var ErrRoundingMode = errors.New("money: invalid rounding mode")

// RoundingMode specifies how a fractional minor unit becomes an integer.
// Callers must choose a mode explicitly; zero is not a valid mode.
type RoundingMode uint8

const (
	// RoundTowardZero discards the fractional part.
	RoundTowardZero RoundingMode = iota + 1
	// RoundAwayFromZero rounds any fractional part away from zero.
	RoundAwayFromZero
	// RoundFloor rounds toward negative infinity.
	RoundFloor
	// RoundCeiling rounds toward positive infinity.
	RoundCeiling
	// RoundHalfAwayFromZero rounds to nearest, with ties away from zero.
	// This is CashFlux's conversion and allocation rounding policy.
	RoundHalfAwayFromZero
	// RoundHalfEven rounds to nearest, with ties to the even integer.
	RoundHalfEven
)

// Add returns a+b, or ErrOverflow if the result does not fit in int64.
func Add(a, b int64) (int64, error) {
	if (b > 0 && a > math.MaxInt64-b) || (b < 0 && a < math.MinInt64-b) {
		return 0, fmt.Errorf("%w: %d + %d", ErrOverflow, a, b)
	}
	return a + b, nil
}

// Sub returns a-b, or ErrOverflow if the result does not fit in int64.
func Sub(a, b int64) (int64, error) {
	if (b < 0 && a > math.MaxInt64+b) || (b > 0 && a < math.MinInt64+b) {
		return 0, fmt.Errorf("%w: %d - %d", ErrOverflow, a, b)
	}
	return a - b, nil
}

// Neg returns -a. Negating MinInt64 returns ErrOverflow.
func Neg(a int64) (int64, error) {
	if a == math.MinInt64 {
		return 0, fmt.Errorf("%w: negate %d", ErrOverflow, a)
	}
	return -a, nil
}

// Abs returns the magnitude of a. MinInt64 returns ErrOverflow.
func Abs(a int64) (int64, error) {
	if a < 0 {
		return Neg(a)
	}
	return a, nil
}

// Mul returns a*b, or ErrOverflow if the result does not fit in int64.
func Mul(a, b int64) (int64, error) {
	if a == 0 || b == 0 {
		return 0, nil
	}
	if b == 1 {
		return a, nil
	}
	if b == -1 {
		if a == math.MinInt64 {
			return 0, fmt.Errorf("money: multiply %d by %d / 1: %w", a, b, ErrOverflow)
		}
		return -a, nil
	}
	if a == 1 {
		return b, nil
	}
	if a == -1 {
		if b == math.MinInt64 {
			return 0, fmt.Errorf("money: multiply %d by %d / 1: %w", a, b, ErrOverflow)
		}
		return -b, nil
	}
	prod := a * b
	if prod/b != a {
		return 0, fmt.Errorf("money: multiply %d by %d / 1: %w", a, b, ErrOverflow)
	}
	return prod, nil
}

// MulDiv returns a*num/den rounded once according to mode. The product uses a
// wide intermediate; only the final rounded result must fit in int64. Negative
// divisors are supported. Zero divisors and invalid modes return errors even
// when a or num is zero.
func MulDiv(a, num, den int64, mode RoundingMode) (int64, error) {
	if result, ok, err := mulDivFast(a, num, den, mode); ok {
		if err != nil {
			return 0, fmt.Errorf("money: multiply %d by %d / %d: %w", a, num, den, err)
		}
		return result, nil
	}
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

// mulDivFast computes a*num/den with exact 128-bit arithmetic and no heap allocations whenever the
// quotient fits in uint64. It falls back to big.Int when the quotient would exceed uint64.
func mulDivFast(a, num, den int64, mode RoundingMode) (int64, bool, error) {
	if mode < RoundTowardZero || mode > RoundHalfEven {
		return 0, true, ErrRoundingMode
	}
	if den == 0 {
		return 0, true, ErrDivisionByZero
	}
	if a == 0 || num == 0 {
		return 0, true, nil
	}
	neg := (a < 0) != (num < 0) != (den < 0)
	ua, un, ud := absU64(a), absU64(num), absU64(den)
	hi, lo := bits.Mul64(ua, un)
	if hi >= ud {
		return 0, false, nil
	}
	q, r := bits.Div64(hi, lo, ud)
	if r != 0 {
		inc := false
		switch mode {
		case RoundAwayFromZero:
			inc = true
		case RoundFloor:
			inc = neg
		case RoundCeiling:
			inc = !neg
		case RoundHalfAwayFromZero, RoundHalfEven:
			// Compare 2*r against ud as r vs ud-r to avoid uint64 overflow.
			other := ud - r
			inc = r > other || (r == other && (mode == RoundHalfAwayFromZero || q&1 != 0))
		}
		if inc {
			if q == math.MaxUint64 {
				return 0, true, ErrOverflow
			}
			q++
		}
	}
	if neg {
		if q > math.MaxInt64 {
			if q == uint64(math.MaxInt64)+1 {
				return math.MinInt64, true, nil
			}
			return 0, true, ErrOverflow
		}
		return -int64(q), true, nil
	}
	if q > math.MaxInt64 {
		return 0, true, ErrOverflow
	}
	return int64(q), true, nil
}

func absU64(v int64) uint64 {
	if v < 0 {
		return uint64(-v)
	}
	return uint64(v)
}

// bigToU128 extracts the magnitude of x into (hi, lo) when it fits in 128 bits, without allocating.
func bigToU128(x *big.Int) (hi, lo uint64, ok bool) {
	words := x.Bits()
	if bits.UintSize == 64 {
		switch len(words) {
		case 0:
			return 0, 0, true
		case 1:
			return 0, uint64(words[0]), true
		case 2:
			return uint64(words[1]), uint64(words[0]), true
		default:
			return 0, 0, false
		}
	}
	if len(words) > 4 {
		return 0, 0, false
	}
	for i := len(words) - 1; i >= 0; i-- {
		hi = (hi << 32) | (lo >> 32)
		lo = (lo << 32) | uint64(words[i])
	}
	return hi, lo, true
}

// div3by2Norm divides 192-bit (p2, p1, p0) by 128-bit (dHi, dLo), requiring dHi > 0 and
// (p2, p1) < (dHi, dLo). It returns the exact 64-bit quotient q along with the normalized
// remainder (rHi, rLo) and normalized divisor (dnHi, dnLo), preserving the exact ratio for rounding.
func div3by2Norm(p2, p1, p0, dHi, dLo uint64) (q, rHi, rLo, dnHi, dnLo uint64) {
	s := uint(bits.LeadingZeros64(dHi))
	var u2, u1, u0 uint64
	if s > 0 {
		rs := 64 - s
		dnHi = (dHi << s) | (dLo >> rs)
		dnLo = dLo << s
		u2 = (p2 << s) | (p1 >> rs)
		u1 = (p1 << s) | (p0 >> rs)
		u0 = p0 << s
	} else {
		dnHi, dnLo = dHi, dLo
		u2, u1, u0 = p2, p1, p0
	}
	if u2 >= dnHi {
		q = math.MaxUint64
	} else {
		q, _ = bits.Div64(u2, u1, dnHi)
	}
	c0, q0 := bits.Mul64(q, dnLo)
	q2, lo1 := bits.Mul64(q, dnHi)
	q1, carry := bits.Add64(lo1, c0, 0)
	q2 += carry
	for q2 > u2 || (q2 == u2 && (q1 > u1 || (q1 == u1 && q0 > u0))) {
		q--
		var borrow uint64
		q0, borrow = bits.Sub64(q0, dnLo, 0)
		q1, borrow = bits.Sub64(q1, dnHi, borrow)
		q2 -= borrow
	}
	var borrow uint64
	rLo, borrow = bits.Sub64(u0, q0, 0)
	rHi, _ = bits.Sub64(u1, q1, borrow)
	return q, rHi, rLo, dnHi, dnLo
}

// mulDiv128 computes ±(ua * (nHi, nLo) / (dHi, dLo)) rounded once according to mode, using exact
// 192-bit / 128-bit arithmetic with zero heap allocations.
func mulDiv128(ua, nHi, nLo, dHi, dLo uint64, neg bool, mode RoundingMode) (int64, error) {
	if mode < RoundTowardZero || mode > RoundHalfEven {
		return 0, ErrRoundingMode
	}
	if dHi == 0 && dLo == 0 {
		return 0, ErrDivisionByZero
	}
	if ua == 0 || (nHi == 0 && nLo == 0) {
		return 0, nil
	}
	c0, p0 := bits.Mul64(ua, nLo)
	p2, lo1 := bits.Mul64(ua, nHi)
	p1, carry := bits.Add64(lo1, c0, 0)
	p2 += carry

	var q, rHi, rLo, dnHi, dnLo uint64
	if dHi == 0 {
		if p2 != 0 || p1 >= dLo {
			return 0, ErrOverflow
		}
		q, rLo = bits.Div64(p1, p0, dLo)
		dnLo = dLo
	} else {
		if p2 > dHi || (p2 == dHi && p1 >= dLo) {
			return 0, ErrOverflow
		}
		q, rHi, rLo, dnHi, dnLo = div3by2Norm(p2, p1, p0, dHi, dLo)
	}
	if rHi != 0 || rLo != 0 {
		inc := false
		switch mode {
		case RoundAwayFromZero:
			inc = true
		case RoundFloor:
			inc = neg
		case RoundCeiling:
			inc = !neg
		case RoundHalfAwayFromZero, RoundHalfEven:
			otherLo, borrow := bits.Sub64(dnLo, rLo, 0)
			otherHi, _ := bits.Sub64(dnHi, rHi, borrow)
			inc = rHi > otherHi || (rHi == otherHi && (rLo > otherLo || (rLo == otherLo && (mode == RoundHalfAwayFromZero || q&1 != 0))))
		}
		if inc {
			if q == math.MaxUint64 {
				return 0, ErrOverflow
			}
			q++
		}
	}
	if neg {
		if q > math.MaxInt64 {
			if q == uint64(math.MaxInt64)+1 {
				return math.MinInt64, nil
			}
			return 0, ErrOverflow
		}
		return -int64(q), nil
	}
	if q > math.MaxInt64 {
		return 0, ErrOverflow
	}
	return int64(q), nil
}

// roundQuotient is the single fractional rounding implementation. It does not
// mutate its inputs. QuoRem truncates toward zero for either divisor sign.
func roundQuotient(num, den *big.Int, mode RoundingMode) (int64, error) {
	if mode < RoundTowardZero || mode > RoundHalfEven {
		return 0, ErrRoundingMode
	}
	if den.Sign() == 0 {
		return 0, ErrDivisionByZero
	}
	var q, r big.Int
	q.QuoRem(num, den, &r)
	if r.Sign() != 0 {
		sign := num.Sign() * den.Sign()
		increment := false
		switch mode {
		case RoundAwayFromZero:
			increment = true
		case RoundFloor:
			increment = sign < 0
		case RoundCeiling:
			increment = sign > 0
		case RoundHalfAwayFromZero, RoundHalfEven:
			var twiceR, absDen big.Int
			twiceR.Abs(&r)
			twiceR.Lsh(&twiceR, 1)
			absDen.Abs(den)
			cmp := twiceR.Cmp(&absDen)
			increment = cmp > 0 || (cmp == 0 && (mode == RoundHalfAwayFromZero || q.Bit(0) != 0))
		}
		if increment {
			q.Add(&q, big.NewInt(int64(sign)))
		}
	}
	if !q.IsInt64() {
		return 0, ErrOverflow
	}
	return q.Int64(), nil
}

// CeilDiv returns the mathematical ceiling of a/den using quotient/remainder.
// Either sign is supported. Division by zero and MinInt64/-1 return errors.
func CeilDiv(a, den int64) (int64, error) {
	if den == 0 {
		return 0, ErrDivisionByZero
	}
	if a == math.MinInt64 && den == -1 {
		return 0, ErrOverflow
	}
	q, r := a/den, a%den
	if r != 0 && (a < 0) == (den < 0) {
		return Add(q, 1)
	}
	return q, nil
}

// SumMinor adds minor-unit integers in argument order, checking every partial
// sum. Callers must ensure that all values use the same currency and precision.
// With no arguments it returns zero.
func SumMinor(values ...int64) (int64, error) {
	var total int64
	for i, value := range values {
		var err error
		total, err = Add(total, value)
		if err != nil {
			return 0, fmt.Errorf("money: sum at index %d: %w", i, err)
		}
	}
	return total, nil
}
