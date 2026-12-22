// SPDX-License-Identifier: MIT

// Package reconcile provides pure logic for statement reconciliation: which sign
// convention an account's figures are in, what a correction has to be, and the
// history of finished reconciliations.
//
// Every figure is a bare int64 in one currency's minor units. The package cannot
// tell currencies apart, so callers must convert or reject mixed currencies before
// calling it.
//
// No platform dependencies; unit-tested on native Go.
package reconcile

import (
	"math"

	"github.com/monstercameron/CashFlux/internal/money"
)

func saturatingSub(a, b int64) int64 {
	if diff, err := money.Sub(a, b); err == nil {
		return diff
	}
	if b < 0 {
		return math.MaxInt64
	}
	return math.MinInt64
}

// DeltaPreview describes the adjustment that will be posted when the user saves
// an "Update balance" (force-to-target) entry. It is purely informational —
// nothing is written; the caller uses it to render a human-readable preview
// ("current $710.00 → entered $1,115.00 = +$405.00 adjustment") before the
// user confirms.
type DeltaPreview struct {
	// CurrentMinor is the account's present balance in minor units (as computed
	// by the caller from the ledger).
	CurrentMinor int64
	// TargetMinor is the balance the user has typed in.
	TargetMinor int64
	// AdjustmentMinor is (TargetMinor − CurrentMinor). Positive means money is
	// added; negative means it is removed. Zero means no adjustment is needed.
	AdjustmentMinor int64
	// NeedsAdjustment is false when the target already equals the current balance
	// (no transaction will be posted).
	NeedsAdjustment bool
}

// PreviewDelta computes what adjustment (if any) a "set balance to target"
// operation would post. Both arguments are in the same currency's minor units. An
// adjustment beyond the int64 range saturates.
func PreviewDelta(currentMinor int64, targetMinor int64) DeltaPreview {
	return newDeltaPreview(currentMinor, targetMinor, saturatingSub(targetMinor, currentMinor))
}

func newDeltaPreview(currentMinor, targetMinor, adj int64) DeltaPreview {
	return DeltaPreview{
		CurrentMinor:    currentMinor,
		TargetMinor:     targetMinor,
		AdjustmentMinor: adj,
		NeedsAdjustment: adj != 0,
	}
}
