// SPDX-License-Identifier: MIT

package money

// RoundStep returns the smallest of 1, 2, 5, 10, 20, 50 and so on times one that goes into top at most
// most times. It is what a control moves by that offers amounts from zero to top. one is what the
// smallest step is, a whole unit of a currency for example; one and most are above zero.
func RoundStep(top, one, most int64) int64 {
	step := one
	for i := 0; top/step > most; i++ {
		if i%3 == 1 {
			step = step / 2 * 5
		} else {
			step *= 2
		}
	}
	return step
}
