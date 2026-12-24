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
		if q > uint64(math.MaxInt64)+1 {
			return 0, true, ErrOverflow
		}
		if q == uint64(math.MaxInt64)+1 {
			return math.MinInt64, true, nil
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
