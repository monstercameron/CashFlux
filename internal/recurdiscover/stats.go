// SPDX-License-Identifier: MIT

package recurdiscover

import (
	"slices"
	"time"
)

// dayOf truncates a time to its UTC calendar day so mixed-zone dates compare and
// subtract as whole days.
func dayOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// daysBetween is the whole-day count from a to b (b after a → positive).
func daysBetween(a, b time.Time) int {
	return int(dayOf(b).Sub(dayOf(a)).Hours()) / 24
}

// medianInt returns the median of a copy of xs (0 for empty). For an even count
// it averages the two central values (integer truncation).
func medianInt(xs []int) int {
	if len(xs) == 0 {
		return 0
	}
	s := slices.Clone(xs)
	slices.Sort(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// medianInt64 is medianInt for int64 (minor-unit amounts).
func medianInt64(xs []int64) int64 {
	if len(xs) == 0 {
		return 0
	}
	s := slices.Clone(xs)
	slices.Sort(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// madInt is the median absolute deviation of xs about the given center.
func madInt(xs []int, center int) int {
	if len(xs) == 0 {
		return 0
	}
	dev := make([]int, len(xs))
	for i, x := range xs {
		d := x - center
		if d < 0 {
			d = -d
		}
		dev[i] = d
	}
	return medianInt(dev)
}

// madInt64 is madInt for int64 amounts.
func madInt64(xs []int64, center int64) int64 {
	if len(xs) == 0 {
		return 0
	}
	dev := make([]int64, len(xs))
	for i, x := range xs {
		d := x - center
		if d < 0 {
			d = -d
		}
		dev[i] = d
	}
	return medianInt64(dev)
}

// absInt returns the absolute value of an int.
func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// absInt64 returns the absolute value of an int64.
func absInt64(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}

// clamp01 constrains a float to [0,1].
func clamp01(x float64) float64 {
	if x < 0 {
		return 0
	}
	if x > 1 {
		return 1
	}
	return x
}
