// SPDX-License-Identifier: MIT

// Package inflation says what a later amount is worth in today's money.
//
// Every figure far ahead (a goal's date, a forecast balance, a retirement pot) is in the money of the
// year it falls in, and people read it as if it were today's. A figure that is shown in today's money
// says so and names the rate it assumed.
//
// A rate of zero changes nothing. A rate that takes everything away is refused: a caller then says
// that it cannot tell, and never shows the later amount as if it were today's.
//
// The rate is read as the decimal number somebody typed and the result is rounded once, half away from
// zero. formal/lean/CashFlux/Inflation.lean and Retirement.lean have the formulas, and
// vectors/inflation.tsv and vectors/prices.tsv the figures the tests compare with.
package inflation

import (
	"fmt"
	"math"

	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	// MaxYears is how far ahead an amount can be.
	MaxYears = 200
	// DefaultRatePct is assumed until a household has set its own: about the long-run average for
	// consumer prices in the US, and round enough to be read as an assumption.
	DefaultRatePct = 3.0

	monthsPerYear = 12
)

// Valid reports whether a yearly percentage can be used.
func Valid(ratePct float64) bool { return ratePct > -100 && ratePct <= 1000 } // float: a percentage

// InToday returns what an amount is worth in today's money when it arrives in so many months and
// prices rise by ratePct a year.
func InToday(amount int64, ratePct float64, months int) (int64, error) { // float: a percentage, read exactly
	if !Valid(ratePct) || months < 0 || months > MaxYears*monthsPerYear {
		return 0, fmt.Errorf("inflation: %v percent over %d months cannot be used", ratePct, months)
	}
	if ratePct == 0 || months == 0 || amount == 0 {
		return amount, nil
	}
	worth, err := discountFactor(ratePct, months)
	if err != nil {
		return 0, fmt.Errorf("inflation: %w", err)
	}
	return worth.Of(amount, money.RoundHalfAwayFromZero)
}

// discountFactor returns what a future amount is multiplied by to express it in today's money:
// (1 + ratePct/100)^(-months/12). Whole years are exact. For a sub-year horizon, the 12th root is
// always taken on a growth factor greater than one (yearly when ratePct > 0, and 1/yearly when
// ratePct < 0) so that the 30-decimal root never loses significant digits or underflows to zero
// under deflation.
func discountFactor(ratePct float64, months int) (money.Rate, error) { // float: a percentage, read exactly
	yearly, err := money.Growth(ratePct)
	if err != nil {
		return money.Rate{}, err
	}
	one, err := money.NewRate(1, 1)
	if err != nil {
		return money.Rate{}, err
	}
	if months%monthsPerYear == 0 {
		prices, err := yearly.Pow(months / monthsPerYear)
		if err != nil {
			return money.Rate{}, err
		}
		return one.Div(prices)
	}
	if ratePct < 0 {
		inv, err := one.Div(yearly)
		if err != nil {
			return money.Rate{}, err
		}
		level, err := inv.Pow(months)
		if err != nil {
			return money.Rate{}, err
		}
		return level.Root(monthsPerYear)
	}
	level, err := yearly.Pow(months)
	if err != nil {
		return money.Rate{}, err
	}
	prices, err := level.Root(monthsPerYear)
	if err != nil {
		return money.Rate{}, err
	}
	return one.Div(prices)
}

// RealMinor is InToday for a caller that counts in years; it reads them to the nearest month.
func RealMinor(amount int64, ratePct, years float64) (int64, bool) { // float: a length of time
	if math.IsNaN(years) || years < 0 || years > MaxYears {
		return 0, false
	}
	months := math.Round(years * monthsPerYear)
	if months < 0 || months > MaxYears*monthsPerYear {
		return 0, false
	}
	worth, err := InToday(amount, ratePct, int(months))
	return worth, err == nil
}
