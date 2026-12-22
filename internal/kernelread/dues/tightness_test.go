// SPDX-License-Identifier: MIT

package dues

import (
	"math/big"
	"testing"
)

func TestTightness(t *testing.T) {
	for _, tt := range []struct {
		start, low, keep int64
		want             Tightness
	}{
		{100, -1, 0, RunsOut}, {-5, -5, 0, RunsOut}, {1000, 499, 500, BelowKeep}, {1000, 900, 950, BelowKeep},
		{1000, 750, 0, Tight}, {1000, 751, 0, Calm}, {1001, 750, 0, Tight}, {1001, 751, 0, Calm}, {0, 0, 0, Calm}, {500, 900, 0, Calm},
	} {
		if got := TightnessOf(tt.start, tt.low, tt.keep); got != tt.want {
			t.Errorf("%d down to %d, keeping %d: %s, want %s", tt.start, tt.low, tt.keep, got, tt.want)
		}
		if exact := big.NewRat(tt.start-tt.low, 1).Cmp(big.NewRat(tt.start, 4)) >= 0; tt.start > 0 && tt.want == Tight != (exact && tt.low >= tt.keep && tt.low >= 0) {
			t.Errorf("%d down to %d is a quarter: %v", tt.start, tt.low, exact)
		}
	}
}
