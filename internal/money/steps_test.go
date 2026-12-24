// SPDX-License-Identifier: MIT

package money

import (
	"math"
	"testing"
)

func TestRoundStep(t *testing.T) {
	for _, c := range []struct{ top, one, most, want int64 }{
		{0, 100, 50, 100}, {80, 100, 50, 100}, {5000, 100, 50, 100}, {5099, 100, 50, 100}, {5100, 100, 50, 200},
		{10199, 100, 50, 200}, {10200, 100, 50, 500}, {25500, 100, 50, 1000}, {50_000_00, 100, 50, 1000_00}, {51_000_00, 100, 50, 2000_00},
		{70, 1, 50, 2}, // a currency without cents
		{math.MaxInt64, 1, 1, 5e18},
	} {
		if got := RoundStep(c.top, c.one, c.most); got != c.want {
			t.Errorf("up to %d by %d, %d times: %d, want %d", c.top, c.one, c.most, got, c.want)
		}
	}
	// Whatever the amount is, the steps are few, and not many more would have been too many.
	for top := int64(1); top < math.MaxInt64/3; top = top*3 + 7 {
		step := RoundStep(top, 1, 50)
		if n := top / step; n > 50 || step > 1 && n < 20 {
			t.Errorf("up to %d: %d steps of %d", top, n, step)
		}
	}
}
