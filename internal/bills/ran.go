// SPDX-License-Identifier: MIT

package bills

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// StoppedOn returns the day on which somebody cancelled or removed a bill, whichever came first, and zero for one that
// goes on. Nobody knows since when a paused one waits.
func StoppedOn(bill domain.Recurring) time.Time {
	out := time.Time{}
	for _, at := range []time.Time{bill.CancelledOn, bill.RemovedOn} {
		if day := dateutil.CalendarDayUTC(at); !at.IsZero() && (out.IsZero() || day.Before(out)) {
			out = day
		}
	}
	return out
}

// RanOn returns those of the bills of a debt that a payment of a day can be for: as they were then, so that what is over
// stays as it is when one of them stops, and a later payment is not for one that has stopped. The last day of a bill is the
// one on which it stopped, unless another one was added that day in its place. Such a new one is not for days before that
// either. The list itself comes back when none of them has stopped.
func RanOn(paying []domain.Recurring, day time.Time) []domain.Recurring {
	if !slices.ContainsFunc(paying, func(bill domain.Recurring) bool { return !StoppedOn(bill).IsZero() }) {
		return paying
	}
	day = dateutil.CalendarDayUTC(day)
	last := day // of the bills that are over: those that stopped before the day
	if !replacedOn(paying, day) {
		last = day.AddDate(0, 0, -1)
	}
	next := time.Time{} // when the next one stops
	for _, bill := range paying {
		if stop := StoppedOn(bill); stop.After(last) && (next.IsZero() || stop.Before(next)) {
			next = stop
		}
	}
	var out []domain.Recurring
	for _, bill := range paying {
		stop := StoppedOn(bill)
		over := !stop.IsZero() && !stop.After(last)
		later := !next.IsZero() && !stop.Equal(next) && !bill.CreatedAt.IsZero() && !dateutil.CalendarDayUTC(bill.CreatedAt).Before(next)
		if !over && !later {
			out = append(out, bill)
		}
	}
	return out
}

// replacedOn reports whether one bill stopped on a day and another one was added on it.
func replacedOn(paying []domain.Recurring, day time.Time) bool {
	return slices.ContainsFunc(paying, func(bill domain.Recurring) bool { return StoppedOn(bill).Equal(day) }) &&
		slices.ContainsFunc(paying, func(bill domain.Recurring) bool {
			return !bill.CreatedAt.IsZero() && dateutil.CalendarDayUTC(bill.CreatedAt).Equal(day) && !StoppedOn(bill).Equal(day)
		})
}
