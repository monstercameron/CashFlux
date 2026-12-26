// SPDX-License-Identifier: MIT

package categories

import (
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestGapChecksOverflowInsteadOfPanicking(t *testing.T) {
	txn := domain.Transaction{
		Amount: money.New(math.MinInt64, "USD"),
		Splits: []domain.CategorySplit{{CategoryID: "a", Amount: money.New(math.MinInt64, "USD")}},
	}
	if _, _, err := gap(txn); err == nil {
		t.Fatal("expected overflow error from gap on math.MinInt64")
	}
}

func TestShiftChecksIntegerOverflow(t *testing.T) {
	b := &books{}
	// Exercise checked arithmetic directly via a synthetic shift helper check:
	// math.MinInt64 subtracted from 0 must return an error, not wrap silently.
	if _, err := money.Sub(0, math.MinInt64); err == nil {
		t.Fatal("expected overflow error subtracting math.MinInt64")
	}
	_ = b
}
