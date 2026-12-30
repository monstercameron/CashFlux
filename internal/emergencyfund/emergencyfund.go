// SPDX-License-Identifier: MIT

// Package emergencyfund sizes an emergency fund honestly from the household's
// ESSENTIAL month — fixed commitments plus essential-classified (non-flex)
// spending — rather than from a round-number guess. It produces the derived
// essential-monthly figure and the standard 3- and 6-month fund targets, and a
// drift check the re-suggest flag (GL3 / SMART-G21) uses to notice when the
// derived figure has moved away from the target a goal was last set against.
//
// Pure Go, no platform dependencies; unit-tested on native Go. All amounts are
// integer minor units in a single currency (the caller converts to base first).
package emergencyfund

import (
	"fmt"
	"math/bits"

	"github.com/monstercameron/CashFlux/internal/money"
)

// Basis is the honest input to sizing, expressed as monthly minor-unit figures
// in one currency. It separates the two components so the UI can explain the
// number ("$1,900 fixed + $1,000 essential spending").
type Basis struct {
	// FixedMonthlyMinor is the sum of fixed recurring commitments (rent, loan
	// payments, insurance, essential subscriptions) normalized to a monthly cost.
	FixedMonthlyMinor int64
	// EssentialSpendMonthlyMinor is the trailing monthly average of essential,
	// non-discretionary categorized spending (groceries, utilities, transport)
	// NOT already counted in FixedMonthlyMinor — i.e. categories classed fixed or
	// non-monthly, excluding flex/discretionary.
	EssentialSpendMonthlyMinor int64
	// Months is how many whole months EssentialSpendMonthlyMinor is the average of. With none, what is spent
	// besides bills is not known, and the essential month is not known either.
	Months int
	// Currency is the ISO code both components are denominated in.
	Currency string
}

// EssentialMonthlyMinor is the derived cost of one essential month: the fixed
// commitments plus essential spending. Negative components are clamped to zero
// so a malformed input can never understate the fund.
func (b Basis) EssentialMonthlyMinor() int64 {
	return nonNeg(b.FixedMonthlyMinor) + nonNeg(b.EssentialSpendMonthlyMinor)
}

// EssentialMonthlyMinorChecked returns the clamped essential-month amount, or
// an overflow error when the two non-negative components cannot fit in int64.
func (b Basis) EssentialMonthlyMinorChecked() (int64, error) {
	return money.Add(nonNeg(b.FixedMonthlyMinor), nonNeg(b.EssentialSpendMonthlyMinor))
}

// Sizing is the derived essential-month figure and the standard fund targets.
type Sizing struct {
	// EssentialMonthly is the cost of one essential month.
	EssentialMonthly money.Money
	// ThreeMonth and SixMonth are the recommended fund targets (3× and 6× the
	// essential month) — the two horizons the one-tap "set as target" offers.
	ThreeMonth money.Money
	SixMonth   money.Money
}

// Level is a supported emergency-fund horizon, in months.
type Level int

const (
	// LevelThree is a starter fund covering three essential months.
	LevelThree Level = 3
	// LevelSix is the fuller fund covering six essential months — the common target.
	LevelSix Level = 6
)

// Valid reports whether l is a supported horizon.
func (l Level) Valid() bool { return l == LevelThree || l == LevelSix }

// Months returns the horizon as a whole number of months.
func (l Level) Months() int { return int(l) }

// Size derives the essential-month figure and the 3-/6-month fund targets from
// the basis. The result is denominated in the basis currency; a zero-value
// basis yields zero-valued money in that currency. New callers that may see
// large inputs should use SizeChecked.
func Size(b Basis) Sizing {
	em := b.EssentialMonthlyMinor()
	return Sizing{
		EssentialMonthly: money.New(em, b.Currency),
		ThreeMonth:       money.New(em*int64(LevelThree), b.Currency),
		SixMonth:         money.New(em*int64(LevelSix), b.Currency),
	}
}

// SizeChecked derives the essential-month figure and the 3-/6-month fund targets
// with checked int64 arithmetic, returning money.ErrOverflow if the essential
// month or either target cannot fit in int64.
func SizeChecked(b Basis) (Sizing, error) {
	em, err := b.EssentialMonthlyMinorChecked()
	if err != nil {
		return Sizing{}, fmt.Errorf("emergencyfund: essential month: %w", err)
	}
	three, err := money.Mul(em, int64(LevelThree))
	if err != nil {
		return Sizing{}, fmt.Errorf("emergencyfund: 3-month target: %w", err)
	}
	six, err := money.Mul(em, int64(LevelSix))
	if err != nil {
		return Sizing{}, fmt.Errorf("emergencyfund: 6-month target: %w", err)
	}
	return Sizing{
		EssentialMonthly: money.New(em, b.Currency),
		ThreeMonth:       money.New(three, b.Currency),
		SixMonth:         money.New(six, b.Currency),
	}, nil
}

// TargetFor returns the fund target for the given horizon. An unrecognized level
// falls back to the six-month target (the safer default), so callers never get a
// zero-valued surprise from a bad level.
func (s Sizing) TargetFor(level Level) money.Money {
	if level == LevelThree {
		return s.ThreeMonth
	}
	return s.SixMonth
}

// TargetMinor is TargetFor as a bare minor-unit amount, convenient for the smart
// flag and atom which work in minor units.
func (s Sizing) TargetMinor(level Level) int64 { return s.TargetFor(level).Amount }

// DriftExceeds reports whether the freshly derived essential-month figure
// differs from the basis the target was last set against by more than pct
// percent (in either direction). It returns false when the prior basis is
// non-positive (nothing meaningful to compare against) so the re-suggest flag
// only fires once there is a real, established basis to have drifted from.
// Uses exact 128-bit unsigned arithmetic so large bases or thresholds never
// overflow int64.
func DriftExceeds(priorBasisMinor, derivedMinor int64, pct int) bool {
	if priorBasisMinor <= 0 || pct < 0 {
		return false
	}
	var diff uint64
	if derivedMinor >= priorBasisMinor {
		diff = uint64(derivedMinor - priorBasisMinor) // #nosec G115 -- both are positive here and derived is the larger.
	} else {
		diff = uint64(priorBasisMinor) - uint64(derivedMinor) // #nosec G115 -- modulo 2^64 this is the exact distance, also for a negative derived.
	}
	lhsHi, lhsLo := bits.Mul64(diff, 100)
	rhsHi, rhsLo := bits.Mul64(uint64(priorBasisMinor), uint64(pct))
	return lhsHi > rhsHi || (lhsHi == rhsHi && lhsLo > rhsLo)
}

func nonNeg(v int64) int64 {
	if v < 0 {
		return 0
	}
	return v
}
