// SPDX-License-Identifier: MIT

package budgeting

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// MendFirstDay repairs a budget that an app before the port has saved. It moved the amounts and the
// carry-over of a budget when its period or the weeks changed, and left its first day where it was. A period
// that begins before the budget does has no limit, so the period with the first day had a limit of zero (#888).
//
// It only acts when the budget shows that this happened: the first day is not the first day of a period, and
// everything else that is recorded is. The period with the first day becomes the first one when an amount is
// recorded for it. Otherwise the budget had no amount of the new kind yet, and begins with the period after
// it. No amount is changed. The result is a budget that MendFirstDay leaves alone.
func MendFirstDay(b domain.Budget, grid Grid) domain.Budget {
	if b.EffectiveFrom.IsZero() || b.RolloverStart.IsZero() || len(b.LimitHistory) == 0 || !b.Period.Valid() {
		return b
	}
	begins := func(day time.Time) bool {
		start, _ := PeriodRangeAnchored(b.Period, day, grid.WeekStart, grid.Payday)
		return start.Equal(day)
	}
	began := dateutil.DayStart(b.EffectiveFrom)
	if begins(began) || !begins(dateutil.DayStart(b.RolloverStart)) {
		return b
	}
	start, end := PeriodRangeAnchored(b.Period, began, grid.WeekStart, grid.Payday)
	latest := ""
	for key := range b.LimitHistory {
		day, err := time.Parse(time.DateOnly, key)
		if err != nil || !begins(day) {
			return b
		}
		if key <= start.Format(time.DateOnly) {
			latest = max(latest, key)
		}
	}
	if b.EffectiveFrom = end; b.LimitHistory[latest] > 0 {
		b.EffectiveFrom = start
	}
	return b
}
