// SPDX-License-Identifier: MIT

package money

import (
	"math"
	"strings"
	"testing"
)

func TestBoundsMatchesTheProvedModel(t *testing.T) {
	vectors(t, "bounds.tsv", 4, func(fields []string) {
		xs := integers(t, strings.Split(fields[0], ",")...)
		wantExceeds := fields[1] == "1"
		wantSum := integers(t, fields[2])[0]
		wantAllFit := fields[3] == "1"

		anyExceeds := false
		for _, x := range xs {
			m := New(x, "USD")
			if m.ExceedsMax() {
				anyExceeds = true
			}
			// ExceedsMax must be symmetric for every negatable amount.
			if x != math.MinInt64 && New(-x, "USD").ExceedsMax() != m.ExceedsMax() {
				t.Errorf("ExceedsMax(%d) != ExceedsMax(%d)", x, -x)
			}
		}
		if anyExceeds != wantExceeds {
			t.Errorf("anyExceeds(%v) = %v, want %v", xs, anyExceeds, wantExceeds)
		}

		gotSum, err := SumMinor(xs...)
		if (err == nil) != wantAllFit {
			t.Errorf("SumMinor(%v) err=%v, wantAllFit=%v", xs, err, wantAllFit)
		}
		if !wantExceeds {
			if err != nil {
				t.Errorf("bounded SumMinor(%v) overflowed: %v", xs, err)
			} else if gotSum != wantSum {
				t.Errorf("SumMinor(%v) = %d, want %d", xs, gotSum, wantSum)
			}
		}
	})
}

func TestMaxMinorEdgesAndMaxSumEntries(t *testing.T) {
	for _, tc := range []struct {
		amount int64
		want   bool
	}{
		{0, false},
		{1, false},
		{-1, false},
		{MaxMinor - 1, false},
		{MaxMinor, false},
		{-MaxMinor + 1, false},
		{-MaxMinor, false},
		{MaxMinor + 1, true},
		{-MaxMinor - 1, true},
		{math.MaxInt64, true},
		{math.MinInt64, true},
	} {
		if got := New(tc.amount, "USD").ExceedsMax(); got != tc.want {
			t.Errorf("New(%d).ExceedsMax() = %v, want %v", tc.amount, got, tc.want)
		}
	}

	// Proved in formal/lean/CashFlux/Bounds.lean: summing 92,233 entries of +-MaxMinor never overflows int64.
	const maxSumEntries = 92233
	pos := make([]int64, maxSumEntries)
	neg := make([]int64, maxSumEntries)
	for i := range maxSumEntries {
		pos[i] = MaxMinor
		neg[i] = -MaxMinor
	}
	if got, err := SumMinor(pos...); err != nil || got != maxSumEntries*MaxMinor {
		t.Fatalf("SumMinor(92233 * MaxMinor) = %d, %v", got, err)
	}
	if got, err := SumMinor(neg...); err != nil || got != -maxSumEntries*MaxMinor {
		t.Fatalf("SumMinor(92233 * -MaxMinor) = %d, %v", got, err)
	}
}
