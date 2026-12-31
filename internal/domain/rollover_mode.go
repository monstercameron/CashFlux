// SPDX-License-Identifier: MIT

package domain

import (
	"fmt"
	"maps"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

// RolloverMode controls what a budget does with unused money at the end of a period.
// The empty string is kept distinct from RolloverReset so legacy budgets and budgets
// inheriting the Envelope method continue to behave as before.
type RolloverMode string

const (
	// RolloverInherit keeps legacy or inherited behavior: Rollover: true or the Envelope
	// method carries balances in this category, otherwise the period resets.
	RolloverInherit RolloverMode = ""
	// RolloverReset explicitly clears unused budget amounts at the end of each period.
	RolloverReset RolloverMode = "reset"
	// RolloverCategory carries the signed period balance forward inside this category.
	RolloverCategory RolloverMode = "category"
	// RolloverPool contributes eligible positive surplus to the household's shared overflow pool.
	RolloverPool RolloverMode = "pool"
)

// Valid reports whether m is one of the persisted rollover mode states.
func (m RolloverMode) Valid() bool {
	switch m {
	case RolloverInherit, RolloverReset, RolloverCategory, RolloverPool:
		return true
	default:
		return false
	}
}

// PoolCoverIn returns the overflow-pool cover recorded for the period starting on
// periodStart in the budget's currency, or 0 if none is stored.
func (b Budget) PoolCoverIn(periodStart time.Time) int64 {
	if b.PeriodPoolCovers == nil {
		return 0
	}
	return b.PeriodPoolCovers[periodStart.Format(time.DateOnly)]
}

// WithPeriodPoolCover returns a copy of b with delta added to the overflow-pool cover
// for the period starting on periodStart. The receiver map is never mutated.
func (b Budget) WithPeriodPoolCover(periodStart time.Time, delta int64) (Budget, error) {
	key := periodStart.Format(time.DateOnly)
	prev := b.PeriodPoolCovers[key]
	next, err := money.Add(prev, delta)
	if err != nil {
		return Budget{}, fmt.Errorf("budget %q period pool cover: %w", b.ID, err)
	}
	if !money.Keepable(next) {
		return Budget{}, fmt.Errorf("budget %q period pool cover: %w", b.ID, money.ErrOverflow)
	}
	covers := maps.Clone(b.PeriodPoolCovers)
	if next == 0 {
		delete(covers, key)
	} else {
		if covers == nil {
			covers = make(map[string]int64, 1)
		}
		covers[key] = next
	}
	if len(covers) == 0 {
		covers = nil
	}
	b.PeriodPoolCovers = covers
	return b, nil
}

// OverflowDraw is one atomic draw from the household's shared overflow pool into a budget period.
type OverflowDraw struct {
	ID          string    `json:"id"`
	BudgetID    string    `json:"budgetId"`
	BudgetName  string    `json:"budgetName,omitempty"`
	PeriodStart string    `json:"periodStart"`
	At          time.Time `json:"at"`
	AmountMinor int64     `json:"amountMinor"`
}

// OverflowPoolLedger records all draws taken from the shared overflow pool for one currency.
type OverflowPoolLedger struct {
	Currency string         `json:"currency"`
	Draws    []OverflowDraw `json:"draws,omitempty"`
}
