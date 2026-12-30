// SPDX-License-Identifier: MIT

package recurring

import (
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Worth is what flows come to in the base currency. Whole years are added up, so that the total is rounded to
// a month once. Where a year is too large a number, the months rounded one by one have to do.
type Worth struct {
	month, year int64
	noYear      bool
}

// WorthOf returns what one flow comes to: its exact yearly amount is converted, and then divided by 12.
func WorthOf(r domain.Recurring, rates currency.Rates) (Worth, error) {
	year, err := money.Mul(r.Amount.Amount, r.Cadence.TimesAYear())
	if err != nil {
		month, err := MonthlyEquivalent(r)
		if err != nil {
			return Worth{}, err
		}
		converted, err := rates.ToBase(money.New(month, r.Amount.Currency))
		return Worth{month: converted.Amount, noYear: true}, err
	}
	converted, err := rates.ToBase(money.New(year, r.Amount.Currency))
	if err != nil {
		return Worth{}, err
	}
	month, err := money.MulDiv(converted.Amount, 1, 12, money.RoundHalfAwayFromZero)
	return Worth{month: month, year: converted.Amount}, err
}

// Add returns the worth of both together.
func (w Worth) Add(other Worth) (Worth, error) {
	month, err := money.Add(w.month, other.month)
	if err != nil {
		return Worth{}, err
	}
	year, tooLarge := money.Add(w.year, other.year)
	return Worth{month: month, year: year, noYear: w.noYear || other.noYear || tooLarge != nil}, nil
}

// Abs returns the worth without its sign.
func (w Worth) Abs() (Worth, error) {
	month, err := money.Abs(w.month)
	if err != nil {
		return Worth{}, err
	}
	year, tooLarge := money.Abs(w.year)
	return Worth{month: month, year: year, noYear: w.noYear || tooLarge != nil}, nil
}

// PerMonth returns a twelfth of the year, rounded once, half away from zero.
func (w Worth) PerMonth() int64 {
	if w.noYear {
		return w.month
	}
	month, _ := money.MulDiv(w.year, 1, 12, money.RoundHalfAwayFromZero) // a twelfth always fits
	return month
}

// PerPeriod returns the part of one of so many equal periods of a year, rounded towards zero.
func (w Worth) PerPeriod(periods int64) (int64, error) {
	if w.noYear {
		return money.MulDiv(w.month, 12, periods, money.RoundTowardZero)
	}
	return money.MulDiv(w.year, 1, periods, money.RoundTowardZero)
}
