// SPDX-License-Identifier: MIT

package customfields

import (
	"math"
	"testing"
)

// A value that JSON cannot hold passed the check, and saving it then failed without a reason.
func TestWhatIsNoNumberIsRefused(t *testing.T) {
	defs := []Def{{Key: "apr", Label: "APR", Type: TypeNumber}}
	for value, fits := range map[float64]bool{math.NaN(): false, math.Inf(1): false, math.Inf(-1): false, 0: true, -1.5: true, math.MaxFloat64: true} {
		if issues := Validate(defs, map[string]any{"apr": value}); len(issues) == 0 != fits {
			t.Errorf("%v: %v", value, issues)
		}
	}
}
