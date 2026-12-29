// SPDX-License-Identifier: MIT

package budgeting

import (
	"errors"
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestScaleAutoBudgetMinorChecksFinalResultAndSupportedRange(t *testing.T) {
	for _, tc := range []struct {
		name    string
		minor   int64
		pct     int
		want    int64
		wantErr bool
	}{
		{"zero percent", 123, 0, 0, false}, {"identity", math.MaxInt64, 100, math.MaxInt64, false},
		{"truncate fractional minor", 123, 5, 6, false}, {"negative truncates toward zero", -123, 5, -6, false},
		{"non-step percentage valid", 123, 17, 20, false}, {"double", 123, 200, 246, false},
		{"product overflow quotient fits", math.MaxInt64 / 2, 200, math.MaxInt64 - 1, false},
		{"quotient overflow", math.MaxInt64, 200, 0, true},
		{"minimum identity", math.MinInt64, 100, math.MinInt64, false},
		{"minimum double overflow", math.MinInt64, 200, 0, true},
		{"negative percent", 100, -1, 0, true}, {"above supported range", 100, 201, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ScaleAutoBudgetMinor(tc.minor, tc.pct)
			if got != tc.want || (err != nil) != tc.wantErr {
				t.Fatalf("got %d, %v; want %d error=%v", got, err, tc.want, tc.wantErr)
			}
			if tc.name == "quotient overflow" && !errors.Is(err, money.ErrOverflow) {
				t.Fatalf("overflow cause lost: %v", err)
			}
		})
	}
}
