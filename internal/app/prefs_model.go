// SPDX-License-Identifier: MIT

package app

import (
	"fmt"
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

// prefsIncomeMajorSummary formats a configured monthly take-home income in major
// units (e.g. 525000 → "5,250.00"), or returns "" when unset (<= 0).
func prefsIncomeMajorSummary(minor int64) string {
	if minor <= 0 {
		return ""
	}
	whole := minor / 100
	frac := minor % 100
	s := strconv.FormatInt(whole, 10)
	var b strings.Builder
	pre := len(s) % 3
	if pre > 0 {
		b.WriteString(s[:pre])
	}
	for i := pre; i < len(s); i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	if frac == 0 {
		return b.String()
	}
	return fmt.Sprintf("%s.%02d", b.String(), frac)
}

// prefsBenchmarkSummary formats the idle-cash benchmark APR (e.g. 4.5 → "4.5% APR"),
// or returns "" when disabled (<= 0).
func prefsBenchmarkSummary(apr float64) string {
	if apr <= 0 {
		return ""
	}
	return strconv.FormatFloat(apr, 'f', -1, 64) + "% APR"
}
