// SPDX-License-Identifier: MIT

package repay

import "github.com/monstercameron/CashFlux/internal/money"

// Percent returns a yearly rate in percent, as accounts store it. It is false for a rate below zero or
// above most percent. The number reads back as the same rate for up to twelve decimals.
func Percent(rate money.Rate, most int64) (float64, bool) { // float: the form in which an account stores a rate
	const whole = 1e12 // the units of one percent
	size, err := rate.Of(100*whole, money.RoundHalfAwayFromZero)
	if err != nil || rate.Sign() < 0 || size > most*whole {
		return 0, false
	}
	return float64(size) / whole, true
}
