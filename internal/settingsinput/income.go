// SPDX-License-Identifier: MIT

package settingsinput

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// ParseMonthlyIncome parses a monthly-income entry in the household's base currency.
// Blank clears it to 0; non-numbers, negatives, excess decimals, and zero are
// refused with an i18n error key.
func ParseMonthlyIncome(raw, base string, units currency.Units) (amt int64, errKey string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, ""
	}
	amt, err := money.ParseMinor(trimmed, units.Decimals(base))
	if err != nil || amt < 0 {
		return 0, "prefs1.incomeInvalid"
	}
	if amt == 0 {
		return 0, "prefs1.incomeZero"
	}
	return amt, ""
}
