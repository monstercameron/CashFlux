// SPDX-License-Identifier: MIT

package bills

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// RanOn returns those of the bills of a debt that a payment of a day can be for: as they were then, so that what is over
// stays as it is when one of them stops or goes on, and a later payment is not for one that has stopped. The last day of a
// bill is the one on which it stopped, unless another one began that day in its place. Such a new one is not for days
// before that either. The list itself comes back when none of them ever stopped.
func RanOn(paying []domain.Recurring, day time.Time) []domain.Recurring {
	stops := make([][]domain.Stop, len(paying))
	never := true
	for i, bill := range paying {
		stops[i] = bill.Stops()
		never = never && len(stops[i]) == 0
	}
	if never {
		return paying
	}
	day = dateutil.CalendarDayUTC(day)
	last := day // of the bills that are over: those that stopped before the day
	if !replacedOn(paying, stops, day) {
		last = day.AddDate(0, 0, -1)
	}
	turn := time.Time{} // when the next one stops or goes on
	for _, stop := range slices.Concat(stops...) {
		for _, at := range []struct{ on, after time.Time }{{stop.From, last}, {stop.GoesOn, day}} {
			if at.on.After(at.after) && (turn.IsZero() || at.on.Before(turn)) {
				turn = at.on
			}
		}
	}
	var out []domain.Recurring
	for i, bill := range paying {
		over := slices.ContainsFunc(stops[i], func(s domain.Stop) bool { return !s.From.After(last) && s.Has(day) })
		later := !turn.IsZero() && !stopsOn(stops[i], turn) && !bill.CreatedAt.IsZero() && !dateutil.CalendarDayUTC(bill.CreatedAt).Before(turn)
		if !over && !later {
			out = append(out, bill)
		}
	}
	return out
}

// Began reports whether a bill was added on a day, or went on then.
func Began(bill domain.Recurring, stops []domain.Stop, day time.Time) bool {
	return !bill.CreatedAt.IsZero() && dateutil.CalendarDayUTC(bill.CreatedAt).Equal(day) ||
		slices.ContainsFunc(stops, func(s domain.Stop) bool { return s.GoesOn.Equal(day) })
}

func stopsOn(stops []domain.Stop, day time.Time) bool {
	return slices.ContainsFunc(stops, func(s domain.Stop) bool { return s.From.Equal(day) })
}

// replacedOn reports whether one bill stopped on a day and another one began on it.
func replacedOn(paying []domain.Recurring, stops [][]domain.Stop, day time.Time) bool {
	stopped, began := false, false
	for i, bill := range paying {
		if stopsOn(stops[i], day) {
			stopped = true
		} else {
			began = began || Began(bill, stops[i], day)
		}
	}
	return stopped && began
}
