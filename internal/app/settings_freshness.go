// SPDX-License-Identifier: MIT

package app

import (
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// parseFreshnessDays parses a staleness-window input for the kernel's SetAge check.
// An empty, non-integer, or negative value is refused so clearing the field never
// turns reminders off. An explicit "0" maps to settings.AgeNever because the
// current Alerts form documents 0 as "never flag as stale".
func parseFreshnessDays(raw string) (int, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, false
	}
	days, err := strconv.Atoi(trimmed)
	if err != nil || days < 0 {
		return 0, false
	}
	if days == 0 {
		return settings.AgeNever, true
	}
	return days, true
}

// displayFreshnessDays converts a stored staleness window (where 0 or
// settings.AgeNever means never) to the non-negative number shown in the
// current Alerts form.
func displayFreshnessDays(days int) int {
	if days <= 0 {
		return 0
	}
	return days
}
