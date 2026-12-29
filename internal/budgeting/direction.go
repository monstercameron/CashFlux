// SPDX-License-Identifier: MIT

package budgeting

import (
	"maps"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// DirectionOn returns whether a budget was a spending cap or a saving target on day.
// Before the first recorded change it returns what the budget was then.
func DirectionOn(b domain.Budget, day time.Time) domain.BudgetDirection {
	key, latest, earliest := day.Format(time.DateOnly), "", ""
	for from := range b.DirectionHistory {
		if earliest == "" || from < earliest {
			earliest = from
		}
		if from <= key && from > latest {
			latest = from
		}
	}
	switch {
	case latest != "":
		return b.DirectionHistory[latest]
	case earliest != "":
		return b.DirectionHistory[earliest]
	}
	return b.Direction
}

// WithDirectionOf returns b as if it had always had the direction it held on day.
func WithDirectionOf(b domain.Budget, day time.Time) domain.Budget {
	b.Direction = DirectionOn(b, day)
	return b
}

// ChangeDirection updates b.Direction from the start of day's month so past months keep
// the direction they had before the switch.
func ChangeDirection(b domain.Budget, next domain.BudgetDirection, day time.Time) domain.Budget {
	if next == "" {
		next = domain.DirectionSpend
	}
	was := DirectionOn(b, day)
	if was == "" {
		was = domain.DirectionSpend
	}
	b.Direction = next
	if was == next {
		return b
	}
	month := dateutil.MonthStart(dateutil.DayStart(day))
	if !b.EffectiveFrom.IsZero() && !dateutil.DayStart(b.EffectiveFrom).Before(month) {
		b.DirectionHistory = nil
		return b
	}
	monthKey := month.Format(time.DateOnly)
	history := maps.Clone(b.DirectionHistory)
	maps.DeleteFunc(history, func(from string, _ domain.BudgetDirection) bool { return from > monthKey })
	if len(history) == 0 {
		prev := month.AddDate(0, 0, -1).Format(time.DateOnly)
		history = map[string]domain.BudgetDirection{prev: was}
	}
	history[monthKey] = next
	if allDirectionsMatch(history, next) {
		b.DirectionHistory = nil
		return b
	}
	b.DirectionHistory = history
	return b
}

func allDirectionsMatch(history map[string]domain.BudgetDirection, want domain.BudgetDirection) bool {
	for _, dir := range history {
		if dir == "" {
			dir = domain.DirectionSpend
		}
		if dir != want {
			return false
		}
	}
	return true
}
