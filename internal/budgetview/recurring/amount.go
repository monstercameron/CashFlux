// SPDX-License-Identifier: MIT

// Package recurring prepares the Budgets recurring-bills tile from immutable
// snapshots. It has no browser or component-framework dependencies.
package recurring

import (
	"fmt"
	"math/big"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// MonthlyEquivalent returns a twelfth of what an item comes to in a year, rounded once, an exact
// half away from zero, and an error when it does not fit.
func MonthlyEquivalent(r domain.Recurring) (int64, error) {
	return money.MulDiv(r.Amount.Amount, r.Cadence.TimesAYear(), 12, money.RoundHalfAwayFromZero)
}

// AnnualEquivalent normalizes a known billing cadence directly to annual minor
// units. It preserves annual charges without first rounding a monthly amount.
// Daily and unknown cadences have no established annual convention here.
func AnnualEquivalent(r domain.Recurring) (int64, error) {
	if !r.Cadence.Known() || r.Cadence == domain.CadenceDaily {
		return 0, fmt.Errorf("recurring annual amount: unsupported cadence %q", r.Cadence)
	}
	return money.MulDiv(r.Amount.Amount, r.Cadence.TimesAYear(), 1, money.RoundTowardZero)
}

// YearlyBase negates the bill's exact yearly amount into base-currency minor
// units using decimal rates, rounding once half away from zero (#533).
func YearlyBase(r domain.Recurring, base string, rates currency.Rates) (int64, error) {
	yearly, err := money.Mul(r.Amount.Amount, r.Cadence.TimesAYear())
	if err != nil {
		return 0, fmt.Errorf("recurring yearly amount: %w", err)
	}
	positive, err := money.Neg(yearly)
	if err != nil {
		return 0, fmt.Errorf("recurring bill magnitude: %w", err)
	}
	return convertMinorBase(positive, r.Amount.Currency, base, rates)
}

// MonthlyBase negates the normalized bill into base-currency minor units.
// Same-currency values never consult FX. Conversion uses decimal rates and
// rounds once, half away from zero; amounts never pass through floating point.
func MonthlyBase(r domain.Recurring, base string, rates currency.Rates) (int64, error) {
	monthly, err := MonthlyEquivalent(r)
	if err != nil {
		return 0, fmt.Errorf("recurring monthly amount: %w", err)
	}
	positive, err := money.Neg(monthly)
	if err != nil {
		return 0, fmt.Errorf("recurring bill magnitude: %w", err)
	}
	return convertMinorBase(positive, r.Amount.Currency, base, rates)
}

func convertMinorBase(positive int64, fromCode, base string, rates currency.Rates) (int64, error) {
	from, to := normalize(fromCode), normalize(base)
	if from == to {
		return positive, nil
	}
	fromRate, err := decimalRate(from, rates)
	if err != nil {
		return 0, err
	}
	toRate, err := decimalRate(to, rates)
	if err != nil {
		return 0, err
	}
	value := new(big.Rat).SetInt64(positive)
	value.Mul(value, fromRate).Quo(value, toRate)
	precision := new(big.Rat).SetFrac(pow10(rates.TwoDecimals.Decimals(to)), pow10(rates.TwoDecimals.Decimals(from)))
	value.Mul(value, precision)
	return roundMinor(value)
}

// BudgetAmount pairs an unavailable amount with the bill's readable exclusion
// label. Successful conversions carry no exclusion label.
func BudgetAmount(r domain.Recurring, base string, rates currency.Rates, unnamed string) (int64, string, error) {
	amount, err := MonthlyBase(r, base, rates)
	if err != nil {
		return 0, ExcludedLabel(r, unnamed), err
	}
	return amount, "", nil
}

func normalize(code string) string { return strings.ToUpper(strings.TrimSpace(code)) }

func decimalRate(code string, rates currency.Rates) (*big.Rat, error) {
	if code == normalize(rates.Base) {
		return big.NewRat(1, 1), nil
	}
	rate, ok := rates.Rates[code]
	if !ok {
		return nil, fmt.Errorf("recurring FX: %w: %q (base %q)", currency.ErrUnknownRate, code, rates.Base)
	}
	value, ok := new(big.Rat).SetString(rate.String())
	if !ok || value.Sign() <= 0 {
		return nil, fmt.Errorf("recurring FX: invalid rate for %q", code)
	}
	return value, nil
}

func pow10(n int) *big.Int { return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil) }

func roundMinor(value *big.Rat) (int64, error) {
	var quotient, remainder big.Int
	quotient.QuoRem(value.Num(), value.Denom(), &remainder)
	remainder.Abs(&remainder).Lsh(&remainder, 1)
	if remainder.Cmp(value.Denom()) >= 0 {
		quotient.Add(&quotient, big.NewInt(int64(value.Sign())))
	}
	if !quotient.IsInt64() {
		return 0, fmt.Errorf("recurring FX: %w", money.ErrOverflow)
	}
	return quotient.Int64(), nil
}

func monthlyMagnitude(r domain.Recurring) int64 {
	monthly, err := MonthlyEquivalent(r)
	if err != nil {
		return 0
	}
	abs, err := money.Abs(monthly)
	if err != nil {
		return 0
	}
	return abs
}
