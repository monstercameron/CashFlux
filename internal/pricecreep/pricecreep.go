// SPDX-License-Identifier: MIT

// Package pricecreep holds the pure budget-impact preview for the price-creep
// accept flow (XC5): when the user accepts a higher recurring price, this shows
// what the increase does to the affected budget — the before/after usage the
// accept-flow modal renders as two short lines — and the limit bump that would
// keep the budget whole. Pure and deterministic; no syscall/js.
package pricecreep

import (
	"fmt"
	"math"

	"github.com/monstercameron/CashFlux/internal/money"
)

// BudgetImpact is the before/after read of accepting a price increase against
// the recurring's budget. Money fields are minor units in Currency.
type BudgetImpact struct {
	// HasBudget is false when the recurring's category has no budget — the accept
	// flow then shows only the price change, no budget lines.
	HasBudget  bool
	BudgetName string
	Currency   string

	LimitMinor       int64 // the budget's current period limit
	SpentBeforeMinor int64 // spent so far this period
	// DeltaMonthlyMinor is the monthly-equivalent increase the new price adds.
	DeltaMonthlyMinor int64

	BeforePct int // spent / limit, rounded half away from zero
	AfterPct  int // (spent + delta) / limit, rounded half away from zero

	// SuggestedLimitMinor is limit + delta — the "also raise the budget?" target.
	SuggestedLimitMinor int64
}

// Preview computes the budget impact of a monthly-equivalent price increase. When
// hasBudget is false, limitMinor is non-positive, or any intermediate calculation
// overflows int64, HasBudget is false and the derived fields are zeroed.
// Percentages round half away from zero using exact wide-integer arithmetic.
func Preview(budgetName, currency string, limitMinor, spentMinor, deltaMonthlyMinor int64, hasBudget bool) BudgetImpact {
	imp, err := PreviewChecked(budgetName, currency, limitMinor, spentMinor, deltaMonthlyMinor, hasBudget)
	if err != nil {
		return BudgetImpact{
			BudgetName: budgetName, Currency: currency,
			LimitMinor: limitMinor, SpentBeforeMinor: spentMinor, DeltaMonthlyMinor: deltaMonthlyMinor,
		}
	}
	return imp
}

// PreviewChecked computes the budget impact of a monthly-equivalent price
// increase, returning an error on signed 64-bit integer overflow. When hasBudget
// is false or limitMinor is non-positive, HasBudget is false and no error is
// returned. Percentages round half away from zero using exact wide-integer
// arithmetic so large amounts never overflow and negative spending rounds
// symmetrically.
func PreviewChecked(budgetName, currency string, limitMinor, spentMinor, deltaMonthlyMinor int64, hasBudget bool) (BudgetImpact, error) {
	imp := BudgetImpact{
		HasBudget: hasBudget && limitMinor > 0, BudgetName: budgetName, Currency: currency,
		LimitMinor: limitMinor, SpentBeforeMinor: spentMinor, DeltaMonthlyMinor: deltaMonthlyMinor,
	}
	if !imp.HasBudget {
		return imp, nil
	}
	spentAfter, err := money.Add(spentMinor, deltaMonthlyMinor)
	if err != nil {
		return BudgetImpact{}, fmt.Errorf("pricecreep: spent after increase: %w", err)
	}
	suggested, err := money.Add(limitMinor, deltaMonthlyMinor)
	if err != nil {
		return BudgetImpact{}, fmt.Errorf("pricecreep: suggested limit: %w", err)
	}
	beforePct, err := pctChecked(spentMinor, limitMinor)
	if err != nil {
		return BudgetImpact{}, fmt.Errorf("pricecreep: before percentage: %w", err)
	}
	afterPct, err := pctChecked(spentAfter, limitMinor)
	if err != nil {
		return BudgetImpact{}, fmt.Errorf("pricecreep: after percentage: %w", err)
	}
	imp.BeforePct = beforePct
	imp.AfterPct = afterPct
	imp.SuggestedLimitMinor = suggested
	return imp, nil
}

// pctChecked returns round(100 * n / d) half away from zero for a positive
// denominator, or 0 when d <= 0. Uses wide-integer arithmetic via money.MulDiv
// so large numerators do not overflow n*100 and negative numerators round
// symmetrically.
func pctChecked(n, d int64) (int, error) {
	if d <= 0 {
		return 0, nil
	}
	q, err := money.MulDiv(n, 100, d, money.RoundHalfAwayFromZero)
	if err != nil {
		return 0, err
	}
	if q < int64(math.MinInt) || q > int64(math.MaxInt) {
		return 0, fmt.Errorf("percentage %d: %w", q, money.ErrOverflow)
	}
	return int(q), nil
}
