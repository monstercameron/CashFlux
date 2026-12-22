// SPDX-License-Identifier: MIT

package planning

// runwayFromCurve returns after how many months a balance falls below zero, given the balances at the
// end of each month, and whether it does. Zero itself is not below zero, so a balance that ends there
// lasts. Within the month that crosses zero the balance is taken to fall evenly, so a one-time amount
// in that month makes the fraction an approximation. A balance that is below zero from the start lasts
// no time, unless the first month brings it back.
func runwayFromCurve(start int64, curve []int64) (float64, bool) {
	prev := start
	for i, cur := range curve {
		if cur >= 0 {
			prev = cur
			continue
		}
		if prev <= 0 {
			return float64(i), true // float: a number of months to read
		}
		have := float64(prev) // float: as above; the sum of the two may not fit in an int64
		return float64(i) + have/(have-float64(cur)), true
	}
	return 0, false
}
