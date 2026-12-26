// SPDX-License-Identifier: MIT

package emergencyfund

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/money"
)

// Status is the checked emergency-fund position for a household's essential
// monthly baseline, liquid reserves, and target horizon.
type Status struct {
	// Currency is the ISO code all amounts are denominated in.
	Currency string
	// EssentialMonthlyMinor is the non-negative monthly essential cost.
	EssentialMonthlyMinor int64
	// TargetMonths is the clamped non-negative target horizon in months.
	TargetMonths int
	// TargetMinor is EssentialMonthlyMinor * TargetMonths.
	TargetMinor int64
	// ReservesMinor echoes the liquid reserves input.
	ReservesMinor int64
	// ShortfallMinor is max(0, TargetMinor - ReservesMinor): what is still
	// needed to reach TargetMinor (0 when reserves meet or exceed target).
	ShortfallMinor int64
	// HasRunway is true when EssentialMonthlyMinor > 0 so runway is defined.
	HasRunway bool
	// RunwayMonths is whole essential months covered by reserves, floored
	// (0 when reserves <= 0 or HasRunway is false).
	RunwayMonths int64
	// RunwayTenths is essential months covered in tenths (e.g. 35 = 3.5 mo),
	// floored (0 when reserves <= 0 or HasRunway is false).
	RunwayTenths int64
	// HasCoverage is true when TargetMinor > 0 so coverage % is defined.
	HasCoverage bool
	// CoveragePct is floor(reserves * 100 / TargetMinor), reaching 100 iff
	// reserves >= TargetMinor (0 when reserves <= 0 or HasCoverage is false).
	CoveragePct int64
}

// TargetMinorChecked returns max(0, monthlyEssentialMinor) * max(0, targetMonths),
// returning money.ErrOverflow if the product does not fit in int64.
func TargetMinorChecked(monthlyEssentialMinor int64, targetMonths int) (int64, error) {
	em := nonNeg(monthlyEssentialMinor)
	if targetMonths <= 0 || em == 0 {
		return 0, nil
	}
	target, err := money.Mul(em, int64(targetMonths))
	if err != nil {
		return 0, fmt.Errorf("emergencyfund: target: %w", err)
	}
	return target, nil
}

// ShortfallChecked returns max(0, targetMinor - reservesMinor) with checked
// subtraction so overdrawn reserves never silently wrap int64.
func ShortfallChecked(targetMinor, reservesMinor int64) (int64, error) {
	if reservesMinor >= targetMinor {
		return 0, nil
	}
	gap, err := money.Sub(targetMinor, reservesMinor)
	if err != nil {
		return 0, fmt.Errorf("emergencyfund: shortfall: %w", err)
	}
	return gap, nil
}

// RunwayMonthsChecked returns whole essential months covered by reservesMinor
// (floored). It returns (0, false) when monthlyEssentialMinor <= 0 so callers
// never divide by zero or show a fake runway, and (0, true) when reservesMinor <= 0.
func RunwayMonthsChecked(reservesMinor, monthlyEssentialMinor int64) (int64, bool) {
	if monthlyEssentialMinor <= 0 {
		return 0, false
	}
	if reservesMinor <= 0 {
		return 0, true
	}
	return reservesMinor / monthlyEssentialMinor, true
}

// RunwayTenthsChecked returns essential months covered by reservesMinor in
// tenths of a month, floored (conservative: cash never lasts shorter than
// reported). Returns (0, false, nil) when monthlyEssentialMinor <= 0, and
// (0, true, nil) when reservesMinor <= 0.
func RunwayTenthsChecked(reservesMinor, monthlyEssentialMinor int64) (int64, bool, error) {
	if monthlyEssentialMinor <= 0 {
		return 0, false, nil
	}
	if reservesMinor <= 0 {
		return 0, true, nil
	}
	tenths, err := money.MulDiv(reservesMinor, 10, monthlyEssentialMinor, money.RoundTowardZero)
	if err != nil {
		return 0, false, fmt.Errorf("emergencyfund: runway tenths: %w", err)
	}
	return tenths, true, nil
}

// CoveragePctChecked returns floor(reservesMinor * 100 / targetMinor). Floor
// rounding ensures 100% is reported if and only if reservesMinor >= targetMinor.
// Returns (0, false, nil) when targetMinor <= 0, and (0, true, nil) when
// reservesMinor <= 0.
func CoveragePctChecked(reservesMinor, targetMinor int64) (int64, bool, error) {
	if targetMinor <= 0 {
		return 0, false, nil
	}
	if reservesMinor <= 0 {
		return 0, true, nil
	}
	pct, err := money.MulDiv(reservesMinor, 100, targetMinor, money.RoundTowardZero)
	if err != nil {
		return 0, false, fmt.Errorf("emergencyfund: coverage pct: %w", err)
	}
	return pct, true, nil
}

// Evaluate computes the checked emergency-fund position for b, reservesMinor,
// and targetMonths. Negative basis components and negative targetMonths clamp
// to zero; overflow in any derived figure returns an error with a zero Status.
func Evaluate(b Basis, reservesMinor int64, targetMonths int) (Status, error) {
	em, err := b.EssentialMonthlyMinorChecked()
	if err != nil {
		return Status{}, fmt.Errorf("emergencyfund: essential month: %w", err)
	}
	months := max(targetMonths, 0)
	target, err := TargetMinorChecked(em, months)
	if err != nil {
		return Status{}, err
	}
	shortfall, err := ShortfallChecked(target, reservesMinor)
	if err != nil {
		return Status{}, err
	}
	runwayMonths, hasRunway := RunwayMonthsChecked(reservesMinor, em)
	runwayTenths, _, err := RunwayTenthsChecked(reservesMinor, em)
	if err != nil {
		return Status{}, err
	}
	coveragePct, hasCoverage, err := CoveragePctChecked(reservesMinor, target)
	if err != nil {
		return Status{}, err
	}
	return Status{
		Currency:              b.Currency,
		EssentialMonthlyMinor: em,
		TargetMonths:          months,
		TargetMinor:           target,
		ReservesMinor:         reservesMinor,
		ShortfallMinor:        shortfall,
		HasRunway:             hasRunway,
		RunwayMonths:          runwayMonths,
		RunwayTenths:          runwayTenths,
		HasCoverage:           hasCoverage,
		CoveragePct:           coveragePct,
	}, nil
}
