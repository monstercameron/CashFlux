// SPDX-License-Identifier: MIT

package money

import (
	"testing"
)

func TestRoundingModesMatchTheProvedModel(t *testing.T) {
	vectors(t, "rounding-modes.tsv", 5, func(fields []string) {
		v := integers(t, fields...)
		mode := RoundingMode(v[0])
		a, num, den, want := v[1], v[2], v[3], v[4]
		got, err := MulDiv(a, num, den, mode)
		if err != nil || got != want {
			t.Errorf("MulDiv(%d, %d, %d, mode=%d) = (%d, %v), want %d", a, num, den, mode, got, err, want)
		}
		if mode == RoundCeiling && num == 1 {
			gotCeil, ceilErr := CeilDiv(a, den)
			if ceilErr != nil || gotCeil != want {
				t.Errorf("CeilDiv(%d, %d) = (%d, %v), want %d", a, den, gotCeil, ceilErr, want)
			}
		}
	})
}
