// SPDX-License-Identifier: MIT

package money

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
)

// ErrInvalidRate is returned for a rate that is not a finite number.
var ErrInvalidRate = errors.New("money: invalid rate")

// Rate is an exact fraction that money is multiplied by: an exchange rate, an interest rate, a
// share. The zero value is a rate of zero.
//
// Rates are stored in the dataset as float64. RateOf reads one as the decimal number the person
// typed, so 1.005 means exactly 1005/1000 and not the nearest binary fraction, which is slightly
// smaller and would round 1.00 × 1.005 down to 1.00. formal/lean proves the rounding rules.
//
// Compare rates with Cmp. Two with the same value have different pointers, so == does not compile.
// They are always in lowest terms, so reflect.DeepEqual tells whether they are equal too.
type Rate struct {
	_        [0]func()
	num, den *big.Int // den is positive; both nil means zero
}

// lowest returns num/den in lowest terms.
func lowest(num, den *big.Int) Rate { return fromRat(new(big.Rat).SetFrac(num, den)) }

// fromRat takes value over, which math/big keeps in lowest terms.
func fromRat(value *big.Rat) Rate {
	if value.Sign() == 0 {
		return Rate{}
	}
	return Rate{num: value.Num(), den: value.Denom()}
}

// NewRate returns num/den.
func NewRate(num, den int64) (Rate, error) {
	if den == 0 {
		return Rate{}, ErrDivisionByZero
	}
	return lowest(big.NewInt(num), big.NewInt(den)), nil
}

// RateOf returns the shortest decimal number that v stands for, as an exact fraction.
func RateOf(v float64) (Rate, error) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return Rate{}, ErrInvalidRate
	}
	mantissa, exponent, _ := strings.Cut(strconv.FormatFloat(v, 'e', -1, 64), "e")
	whole, fraction, _ := strings.Cut(mantissa, ".")
	digits, ok := new(big.Int).SetString(whole+fraction, 10)
	power, err := strconv.Atoi(exponent)
	if !ok || err != nil {
		return Rate{}, fmt.Errorf("%w: %v", ErrInvalidRate, v)
	}
	if power -= len(fraction); power < 0 {
		return lowest(digits, powerOfTen(-power)), nil
	}
	return lowest(digits.Mul(digits, powerOfTen(power)), big.NewInt(1)), nil
}

// Percent returns v percent as an exact fraction: 7 is 7/100. It reads v like RateOf.
func Percent(v float64) (Rate, error) {
	r, err := RateOf(v)
	if err != nil || r.Sign() == 0 {
		return Rate{}, err
	}
	return lowest(r.num, new(big.Int).Mul(r.den, big.NewInt(100))), nil
}

// Growth returns 1 + v percent, which is what an amount is multiplied by when it grows by v percent.
func Growth(v float64) (Rate, error) {
	r, err := Percent(v)
	if err != nil {
		return Rate{}, err
	}
	return r.Add(Rate{num: big.NewInt(1), den: big.NewInt(1)}), nil
}

// Sign returns -1, 0 or +1.
func (r Rate) Sign() int {
	if r.num == nil {
		return 0
	}
	return r.num.Sign()
}

// Add returns r+s, exactly.
func (r Rate) Add(s Rate) Rate {
	switch {
	case r.Sign() == 0:
		return s
	case s.Sign() == 0:
		return r
	}
	return fromRat(new(big.Rat).Add(r.reduced(), s.reduced()))
}

// Pow returns r multiplied by itself n times, exactly. A power of zero is one; a negative one is an
// error.
func (r Rate) Pow(n int) (Rate, error) {
	if n < 0 {
		return Rate{}, fmt.Errorf("%w: power of %d", ErrInvalidRate, n)
	}
	if n > 0 && r.Sign() == 0 {
		return Rate{}, nil
	}
	if n == 0 {
		return Rate{num: big.NewInt(1), den: big.NewInt(1)}, nil
	}
	power := big.NewInt(int64(n))
	// Powers of two numbers without a common factor have none either.
	return Rate{num: new(big.Int).Exp(r.num, power, nil), den: new(big.Int).Exp(r.den, power, nil)}, nil
}

// rootPlaces is how many decimals Root keeps. On the largest amount that fits in int64 the missing
// part is less than a millionth of a minor unit.
const rootPlaces = 30

// Root returns the rate that gives r when it is multiplied by itself n times, cut after 30 decimals:
// the monthly growth for a yearly one is Root(12). formal/lean/CashFlux/SavingGrowth.lean proves
// that its power is not above r, and that one more unit in the last decimal would be.
func (r Rate) Root(n int) (Rate, error) {
	if n < 1 || r.Sign() < 0 {
		return Rate{}, fmt.Errorf("%w: root %d", ErrInvalidRate, n)
	}
	if r.Sign() == 0 || n == 1 {
		return r, nil
	}
	size := new(big.Int).Mul(r.num, powerOfTen(rootPlaces*n))
	size.Quo(size, r.den)
	if size.Sign() == 0 {
		return Rate{}, nil
	}
	// Newton's method from above: it falls until it reaches the whole root and then stops.
	degree, less := big.NewInt(int64(n)), big.NewInt(int64(n-1))
	root := new(big.Int).Lsh(big.NewInt(1), uint(size.BitLen()/n+1)) // #nosec G115 -- a length is not negative
	for {
		next := new(big.Int).Exp(root, less, nil)
		next.Quo(size, next)
		next.Add(next, new(big.Int).Mul(root, less))
		next.Quo(next, degree)
		if next.Cmp(root) >= 0 {
			return lowest(root, powerOfTen(rootPlaces)), nil
		}
		root = next
	}
}

// Mul returns r×s, exactly.
func (r Rate) Mul(s Rate) Rate {
	if r.Sign() == 0 || s.Sign() == 0 {
		return Rate{}
	}
	return lowest(new(big.Int).Mul(r.num, s.num), new(big.Int).Mul(r.den, s.den))
}

// Div returns r÷s, exactly, or ErrDivisionByZero.
func (r Rate) Div(s Rate) (Rate, error) {
	if s.Sign() == 0 {
		return Rate{}, ErrDivisionByZero
	}
	if r.Sign() == 0 {
		return Rate{}, nil
	}
	return lowest(new(big.Int).Mul(r.num, s.den), new(big.Int).Mul(r.den, s.num)), nil
}

// Of returns amount×r, rounded once. Only the rounded result has to fit in int64.
func (r Rate) Of(amount int64, mode RoundingMode) (int64, error) {
	if r.num == nil {
		result, _, err := mulDivFast(amount, 0, 1, mode)
		if err != nil {
			return 0, fmt.Errorf("money: apply a rate to %d: %w", amount, err)
		}
		return result, nil
	}
	if r.num.IsInt64() && r.den.IsInt64() {
		if result, ok, err := mulDivFast(amount, r.num.Int64(), r.den.Int64(), mode); ok {
			if err != nil {
				return 0, fmt.Errorf("money: apply a rate to %d: %w", amount, err)
			}
			return result, nil
		}
	}
	if nHi, nLo, nOK := bigToU128(r.num); nOK {
		if dHi, dLo, dOK := bigToU128(r.den); dOK {
			neg := (amount < 0) != (r.num.Sign() < 0) != (r.den.Sign() < 0)
			result, err := mulDiv128(absU64(amount), nHi, nLo, dHi, dLo, neg, mode)
			if err != nil {
				return 0, fmt.Errorf("money: apply a rate to %d: %w", amount, err)
			}
			return result, nil
		}
	}
	num := new(big.Int).Mul(big.NewInt(amount), r.num)
	result, err := roundQuotient(num, r.den, mode)
	if err != nil {
		return 0, fmt.Errorf("money: apply a rate to %d: %w", amount, err)
	}
	return result, nil
}

func powerOfTen(n int) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil)
}
