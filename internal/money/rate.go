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
type Rate struct {
	num, den *big.Int // den is positive; both nil means zero
}

// NewRate returns num/den.
func NewRate(num, den int64) (Rate, error) {
	if den == 0 {
		return Rate{}, ErrDivisionByZero
	}
	r := Rate{num: big.NewInt(num), den: big.NewInt(den)}
	if den < 0 {
		r.num.Neg(r.num)
		r.den.Neg(r.den)
	}
	return r, nil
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
	r := Rate{num: digits, den: big.NewInt(1)}
	power -= len(fraction)
	if power >= 0 {
		r.num.Mul(r.num, powerOfTen(power))
	} else {
		r.den = powerOfTen(-power)
	}
	return r, nil
}

// Sign returns -1, 0 or +1.
func (r Rate) Sign() int {
	if r.num == nil {
		return 0
	}
	return r.num.Sign()
}

// Mul returns r×s, exactly.
func (r Rate) Mul(s Rate) Rate {
	if r.Sign() == 0 || s.Sign() == 0 {
		return Rate{}
	}
	return Rate{num: new(big.Int).Mul(r.num, s.num), den: new(big.Int).Mul(r.den, s.den)}
}

// Div returns r÷s, exactly, or ErrDivisionByZero.
func (r Rate) Div(s Rate) (Rate, error) {
	if s.Sign() == 0 {
		return Rate{}, ErrDivisionByZero
	}
	if r.Sign() == 0 {
		return Rate{}, nil
	}
	out := Rate{num: new(big.Int).Mul(r.num, s.den), den: new(big.Int).Mul(r.den, s.num)}
	if out.den.Sign() < 0 {
		out.num.Neg(out.num)
		out.den.Neg(out.den)
	}
	return out, nil
}

// Of returns amount×r, rounded once. Only the rounded result has to fit in int64.
func (r Rate) Of(amount int64, mode RoundingMode) (int64, error) {
	num, den := new(big.Int), big.NewInt(1)
	if r.num != nil {
		num.Mul(big.NewInt(amount), r.num)
		den = r.den
	}
	result, err := roundQuotient(num, den, mode)
	if err != nil {
		return 0, fmt.Errorf("money: apply a rate to %d: %w", amount, err)
	}
	return result, nil
}

func powerOfTen(n int) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil)
}
