// SPDX-License-Identifier: MIT

// Package settingsinput contains native validation for numeric settings inputs.
package settingsinput

import (
	"math"
	"strconv"
	"strings"
)

// ParseIdleCashBenchmarkAPR parses a finite, nonnegative benchmark percentage.
// Invalid, negative, or non-finite input returns zero, disabling the benchmark.
func ParseIdleCashBenchmarkAPR(raw string) float64 {
	apr, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || apr < 0 || math.IsNaN(apr) || math.IsInf(apr, 0) {
		return 0
	}
	return apr
}
