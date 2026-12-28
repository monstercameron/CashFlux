// SPDX-License-Identifier: MIT

// Package carduse says how much of the limit of a credit card is used. Every page that names this
// percentage asks here, so that it is the same one everywhere.
package carduse

import "github.com/monstercameron/CashFlux/internal/money"

// Target is the part of a limit, in percent, that many lenders like to see at most.
const Target = 30

// Percent returns how much of a limit is used, to the nearest whole percent. More than Target never
// reads as Target, more than the whole limit never as 100, and something never as nothing. It is false
// without a limit. Amounts are in minor units of one currency; an owed amount below zero was paid too
// much and uses nothing. The Lean model is in formal/lean/CashFlux/Credit.lean.
func Percent(owed, limit int64) (int, bool, error) {
	if limit <= 0 {
		return 0, false, nil
	}
	owed = max(0, owed)
	percent, err := money.MulDiv(owed, 100, limit, money.RoundHalfAwayFromZero)
	if err != nil {
		return 0, false, err
	}
	return honest(percent, owed > 0, Pay(owed, limit) > 0, owed > limit), true, nil
}

// honest puts a rounded percentage one up where it would hide that something is owed, or that it is more
// than Target or than the limit.
func honest(percent int64, owes, aboveTarget, aboveLimit bool) int {
	if percent == 0 && owes || percent == Target && aboveTarget || percent == 100 && aboveLimit {
		percent++
	}
	return int(percent)
}

// Pay returns the smallest payment after which at most Target percent of the limit are used, or zero
// when that is so already or there is no limit.
func Pay(owed, limit int64) int64 {
	if limit <= 0 || owed <= 0 {
		return 0
	}
	// Whole hundreds first, so that nothing overflows.
	return max(0, owed-(limit/100*Target+limit%100*Target/100))
}

// Excess returns what is owed above the limit, or zero.
func Excess(owed, limit int64) int64 {
	if limit <= 0 {
		return 0
	}
	return max(0, max(0, owed)-limit)
}
