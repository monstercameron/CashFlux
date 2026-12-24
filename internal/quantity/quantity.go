// SPDX-License-Identifier: MIT

// Package quantity keeps numbers of shares and prices of one share exactly as somebody wrote them.
//
// Cents are too coarse for both: a fund costs 12.3456, a coin 0.000023, and a dividend that is
// reinvested buys 0.0417 shares. What a holding is worth is the exact product of the two, rounded
// once to the minor units of its currency. formal/lean/CashFlux/Investments.lean proves that step.
package quantity

import (
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/money"
)

// Places is how many decimals a Decimal has.
const Places = 8

// One is the Decimal for 1.
const One Decimal = 100_000_000

// Decimal is a number in hundred-millionths: 1.5 is 150000000. In JSON it is the plain number 1.5.
type Decimal int64

var (
	// ErrInvalid means that a text is not a number.
	ErrInvalid = errors.New("quantity: not a number")
	// ErrTooFine means that a number has more than Places decimals.
	ErrTooFine = errors.New("quantity: too many decimals")
	// ErrRange means that a number is too large to keep.
	ErrRange = errors.New("quantity: out of range")
)

// Parse reads a plain number with a dot, such as 19.6. It never rounds: a number with more decimals
// than fit is ErrTooFine.
func Parse(text string) (Decimal, error) {
	text = strings.TrimSpace(text)
	digits, negative := strings.CutPrefix(text, "-")
	if !negative {
		digits = strings.TrimPrefix(digits, "+")
	}
	whole, fraction, _ := strings.Cut(digits, ".")
	if whole+fraction == "" || strings.Trim(whole+fraction, "0123456789") != "" {
		return 0, fmt.Errorf("%w: %q", ErrInvalid, text)
	}
	fraction = strings.TrimRight(fraction, "0")
	if len(fraction) > Places {
		return 0, fmt.Errorf("%w: %q", ErrTooFine, text)
	}
	units := whole + fraction + strings.Repeat("0", Places-len(fraction))
	if negative {
		units = "-" + units
	}
	value, err := strconv.ParseInt(units, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: %q", ErrRange, text)
	}
	return Decimal(value), nil
}

// Nearest reads a number like Parse, but rounds one with more decimals than fit to the nearest
// hundred-millionth. It is for files of others, which write coins with eighteen decimals.
func Nearest(text string) (Decimal, error) {
	value, err := Parse(text)
	if !errors.Is(err, ErrTooFine) {
		return value, err
	}
	at := strings.IndexByte(text, '.') + 1 + Places
	if value, err = Parse(text[:at]); err != nil || text[at] < '5' {
		return value, err
	}
	if strings.HasPrefix(strings.TrimSpace(text), "-") {
		return value.Sub(1)
	}
	return value.Add(1)
}

// FromFloat reads a stored float64 as the decimal number somebody typed, to the nearest
// hundred-millionth. Sums that older versions worked out in binary, such as 0.30000000000000004,
// come back as what was meant.
func FromFloat(v float64) (Decimal, error) {
	rate, err := money.RateOf(v)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return fromRate(rate)
}

func fromRate(rate money.Rate) (Decimal, error) {
	value, err := rate.Of(int64(One), money.RoundHalfAwayFromZero)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrRange, err)
	}
	return Decimal(value), nil
}

// Float returns the float64 the dataset stores. It is ErrRange when the number would not come back
// from it unchanged, which takes sixteen digits or more.
func (d Decimal) Float() (float64, error) {
	v, err := strconv.ParseFloat(d.String(), 64)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrRange, err)
	}
	if back, err := FromFloat(v); err != nil || back != d {
		return 0, fmt.Errorf("%w: %s has too many digits", ErrRange, d)
	}
	return v, nil
}

// String returns the number without trailing zeros, such as 19.6.
func (d Decimal) String() string {
	magnitude := new(big.Int).Abs(big.NewInt(int64(d))).String()
	if len(magnitude) <= Places {
		magnitude = strings.Repeat("0", Places+1-len(magnitude)) + magnitude
	}
	cut := len(magnitude) - Places
	text := strings.TrimRight(magnitude[:cut]+"."+magnitude[cut:], "0")
	text = strings.TrimSuffix(text, ".")
	if d < 0 {
		text = "-" + text
	}
	return text
}

// MarshalJSON writes the plain number.
func (d Decimal) MarshalJSON() ([]byte, error) { return []byte(d.String()), nil }

// UnmarshalJSON reads any JSON number, to the nearest hundred-millionth.
func (d *Decimal) UnmarshalJSON(raw []byte) error {
	text := string(raw)
	if text == "null" {
		return nil
	}
	value, err := Parse(text)
	if errors.Is(err, ErrInvalid) || errors.Is(err, ErrTooFine) {
		v, floatErr := strconv.ParseFloat(text, 64)
		if floatErr != nil {
			return fmt.Errorf("%w: %s", ErrInvalid, text)
		}
		value, err = FromFloat(v)
	}
	if err != nil {
		return err
	}
	*d = value
	return nil
}

// Rate returns the number as an exact fraction.
func (d Decimal) Rate() money.Rate {
	rate, _ := money.NewRate(int64(d), int64(One)) // One is not zero
	return rate
}

// Add returns d+e, or ErrRange.
func (d Decimal) Add(e Decimal) (Decimal, error) {
	sum, err := money.Add(int64(d), int64(e))
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrRange, err)
	}
	return Decimal(sum), nil
}

// Sub returns d-e, or ErrRange.
func (d Decimal) Sub(e Decimal) (Decimal, error) {
	rest, err := money.Sub(int64(d), int64(e))
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrRange, err)
	}
	return Decimal(rest), nil
}

// Sum adds numbers up, or returns ErrRange.
func Sum(values ...Decimal) (Decimal, error) {
	var sum Decimal
	for _, value := range values {
		var err error
		if sum, err = sum.Add(value); err != nil {
			return 0, err
		}
	}
	return sum, nil
}

// Value returns what a number of shares is worth at a price, in minor units of a currency with that
// many decimals. The product is exact and rounded once, half away from zero.
func Value(shares, price Decimal, decimals int) (int64, error) {
	scale, err := scaleOf(decimals)
	if err != nil {
		return 0, err
	}
	value, err := shares.Rate().Mul(price.Rate()).Of(scale, money.RoundHalfAwayFromZero)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrRange, err)
	}
	return value, nil
}

// FromMinor returns an amount in minor units as a number of main units: 1999 cents are 19.99.
func FromMinor(minor int64, decimals int) (Decimal, error) {
	scale, err := scaleOf(decimals)
	if err != nil {
		return 0, err
	}
	rate, err := money.NewRate(minor, scale)
	if err != nil {
		return 0, err
	}
	return fromRate(rate)
}

// Minor returns the number as whole minor units, rounded half away from zero.
func (d Decimal) Minor(decimals int) (int64, error) {
	scale, err := scaleOf(decimals)
	if err != nil {
		return 0, err
	}
	return d.Rate().Of(scale, money.RoundHalfAwayFromZero)
}

func scaleOf(decimals int) (int64, error) {
	if decimals < 0 || decimals > Places {
		return 0, fmt.Errorf("%w: %d decimals", ErrRange, decimals)
	}
	scale := int64(1)
	for range decimals {
		scale *= 10
	}
	return scale, nil
}
