// SPDX-License-Identifier: MIT

package recurring

import "github.com/monstercameron/CashFlux/internal/domain"

// MonthDays are the two days of the month on which something comes that comes twice a month.
type MonthDays = domain.MonthDays

// LastDayOfMonth, as one of the MonthDays, is the last day of every month.
const LastDayOfMonth = domain.LastDayOfMonth

// MonthDaysOf returns two days in the order of the month, and false when they cannot be the two days of an item.
func MonthDaysOf(one, other int) (MonthDays, bool) { return domain.MonthDaysOf(one, other) }

// MonthDaysAround returns the two days of an item of which only one is known.
func MonthDaysAround(day int) MonthDays { return domain.MonthDaysAround(day) }
