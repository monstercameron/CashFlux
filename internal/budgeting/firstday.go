// SPDX-License-Identifier: MIT

package budgeting

import (
	"maps"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// MendFirstDay lets a budget begin on the first day of a period. Every budget this app saves does; one from an
// older app, a restored copy or another device may begin within a period. The whole period with its first day
// then counts, with the amount it had on that day and all that was spent in it.
//
// One kind begins with the period after it instead. An app before the port moved the amounts and the
// carry-over of a budget when its period or the weeks changed, and left its first day where it was (#888). When
// all that is recorded is for whole periods and none has an amount for the one with the first day, the budget
// had none there. The result is a budget that MendFirstDay leaves alone.
func MendFirstDay(b domain.Budget, grid Grid) domain.Budget {
	if b.EffectiveFrom.IsZero() || !b.Period.Valid() {
		return b
	}
	began := dateutil.DayStart(b.EffectiveFrom)
	start, end := PeriodRangeAnchored(b.Period, began, grid.WeekStart, grid.Payday)
	if start.Equal(began) {
		return b
	}
	amount, err := BudgetBaseAt(b, began)
	if err != nil {
		return b // An entry has a day that nobody can read, so the budget has no figures either way.
	}
	if beginsAfter(b, start, grid) {
		b.EffectiveFrom = end
		return b
	}
	b.EffectiveFrom = start
	if carry := dateutil.DayStart(b.RolloverStart); !b.RolloverStart.IsZero() && carry.After(start) && carry.Before(end) {
		b.RolloverStart = start
	}
	from, to := start.Format(time.DateOnly), began.Format(time.DateOnly)
	history := copyAmounts(b.LimitHistory)
	maps.DeleteFunc(history, func(key string, _ int64) bool { return key > from && key <= to })
	if first, err := BudgetBaseAt(b, start); err != nil || first != amount || len(history) != len(b.LimitHistory) {
		history[from] = amount.Amount
		b.LimitHistory = history
	}
	return b
}

// beginsAfter reports whether everything recorded for a budget is for whole periods, and none of it is an
// amount for the period that begins on start or for one before it.
func beginsAfter(b domain.Budget, start time.Time, grid Grid) bool {
	begins := func(day time.Time) bool {
		first, _ := PeriodRangeAnchored(b.Period, day, grid.WeekStart, grid.Payday)
		return first.Equal(day)
	}
	if b.RolloverStart.IsZero() || len(b.LimitHistory) == 0 || !begins(dateutil.DayStart(b.RolloverStart)) {
		return false
	}
	latest := ""
	for key := range b.LimitHistory {
		day, err := time.Parse(time.DateOnly, key)
		if err != nil || !begins(day) {
			return false
		}
		if key <= start.Format(time.DateOnly) {
			latest = max(latest, key)
		}
	}
	return b.LimitHistory[latest] <= 0
}
