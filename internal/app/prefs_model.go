// SPDX-License-Identifier: MIT

package app

import (
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/prefs"
)

// prefsWeekStartKey maps a WeekStart preference to its i18n label key.
func prefsWeekStartKey(ws prefs.WeekStart) string {
	switch ws {
	case prefs.WeekMonday:
		return "settings.monday"
	case prefs.WeekSaturday:
		return "settings.saturday"
	default:
		return "settings.sunday"
	}
}

// prefsDateStyleExample returns a short formatted example for the chosen DateStyle.
func prefsDateStyleExample(ds prefs.DateStyle) string {
	switch ds {
	case prefs.DateISO:
		return "2026-06-05"
	case prefs.DateUS:
		return "06/05/2026"
	case prefs.DateEU:
		return "05/06/2026"
	default:
		return "Jun 5, 2026"
	}
}

// prefsMinorPlain formats an exact minor-unit integer using the given number of
// decimal places without floating point or thousands separators.
func prefsMinorPlain(minor int64, decimals int) string {
	neg := minor < 0
	var mag uint64
	if neg {
		mag = uint64(-(minor + 1)) + 1
	} else {
		mag = uint64(minor)
	}
	digits := strconv.FormatUint(mag, 10)
	if decimals > 0 {
		if len(digits) <= decimals {
			digits = strings.Repeat("0", decimals+1-len(digits)) + digits
		}
		point := len(digits) - decimals
		digits = digits[:point] + "." + digits[point:]
	}
	if neg {
		return "-" + digits
	}
	return digits
}

// prefsZeroPlaceholder returns "0" for 0 decimals, "0.00" for 2, "0.000" for 3.
func prefsZeroPlaceholder(decimals int) string {
	if decimals <= 0 {
		return "0"
	}
	return "0." + strings.Repeat("0", decimals)
}

// prefsIncomeMajorSummary formats a configured monthly take-home income in major
// units for a currency with the given number of decimals (e.g. 525000 with 2 →
// "5,250", 525075 with 2 → "5,250.75", 300000 with 0 → "300,000", 1250500 with
// 3 → "1,250.500"), or returns "" when unset (<= 0).
func prefsIncomeMajorSummary(minor int64, decimals int) string {
	if minor <= 0 || decimals < 0 {
		return ""
	}
	plain := prefsMinorPlain(minor, decimals)
	if decimals > 0 {
		plain = strings.TrimSuffix(plain, "."+strings.Repeat("0", decimals))
	}
	intPart, fracPart := plain, ""
	if i := strings.IndexByte(plain, '.'); i >= 0 {
		intPart, fracPart = plain[:i], plain[i:]
	}
	var b strings.Builder
	pre := len(intPart) % 3
	if pre > 0 {
		b.WriteString(intPart[:pre])
	}
	for i := pre; i < len(intPart); i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(intPart[i : i+3])
	}
	return b.String() + fracPart
}

// prefsBenchmarkSummary formats the idle-cash benchmark APR (e.g. 4.5 → "4.5% APR"),
// or returns "" when disabled (<= 0).
func prefsBenchmarkSummary(apr float64) string {
	if apr <= 0 {
		return ""
	}
	return strconv.FormatFloat(apr, 'f', -1, 64) + "% APR"
}
