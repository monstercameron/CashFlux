// SPDX-License-Identifier: MIT

package pricecreep

import (
	"errors"
	"fmt"
	"math/bits"

	"github.com/monstercameron/CashFlux/internal/money"
)

// ErrInvalidPeriods is returned when a non-positive period count per year is supplied.
var ErrInvalidPeriods = errors.New("pricecreep: periods per year must be positive")

// Delta returns the exact signed price change current - previous, returning
// money.ErrOverflow if the difference does not fit in int64.
func Delta(previous, current int64) (int64, error) {
	d, err := money.Sub(current, previous)
	if err != nil {
		return 0, fmt.Errorf("pricecreep: delta: %w", err)
	}
	return d, nil
}

// ExceedsThreshold reports whether current exceeds previous by strictly more
// than thresholdBps basis points (100 bps = 1%, 0 bps = any strict increase).
//
// It returns false whenever previous <= 0 (preventing zero-prior division or
// alerts on non-positive baselines), thresholdBps < 0, or current <= previous
// (unchanged or lower bills never trigger a false alert). Comparison uses exact
// 128-bit unsigned multiplication so (current - previous) * 10000 and
// previous * thresholdBps never overflow int64.
func ExceedsThreshold(previous, current, thresholdBps int64) bool {
	if previous <= 0 || thresholdBps < 0 || current <= previous {
		return false
	}
	delta := uint64(current) - uint64(previous) // #nosec G115 -- current > previous > 0 was checked above.
	lhsHi, lhsLo := bits.Mul64(delta, 10000)
	rhsHi, rhsLo := bits.Mul64(uint64(previous), uint64(thresholdBps))
	return lhsHi > rhsHi || (lhsHi == rhsHi && lhsLo > rhsLo)
}

// YearlyDelta returns delta * periodsPerYear with checked integer arithmetic.
// Non-positive period counts return ErrInvalidPeriods; overflow returns
// money.ErrOverflow.
func YearlyDelta(delta, periodsPerYear int64) (int64, error) {
	if periodsPerYear <= 0 {
		return 0, fmt.Errorf("%w: %d", ErrInvalidPeriods, periodsPerYear)
	}
	yearly, err := money.Mul(delta, periodsPerYear)
	if err != nil {
		return 0, fmt.Errorf("pricecreep: yearly delta: %w", err)
	}
	return yearly, nil
}

// AnnualImpact returns the exact annualized price change
// (current - previous) * periodsPerYear, returning an error if periodsPerYear
// is non-positive or either operation overflows int64.
func AnnualImpact(previous, current, periodsPerYear int64) (int64, error) {
	if periodsPerYear <= 0 {
		return 0, fmt.Errorf("%w: %d", ErrInvalidPeriods, periodsPerYear)
	}
	delta, err := Delta(previous, current)
	if err != nil {
		return 0, err
	}
	return YearlyDelta(delta, periodsPerYear)
}
