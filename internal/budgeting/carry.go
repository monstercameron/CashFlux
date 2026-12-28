// SPDX-License-Identifier: MIT

package budgeting

import (
	"maps"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// carriedThen returns how a budget carried money over in the period that begins on a day, when it stopped to do so after
// that. ended is true for a day before such a stop, also when the budget did not carry over yet on it.
func carriedThen(b domain.Budget, start time.Time) (was domain.CarriedOver, carried, ended bool) {
	key, next := start.Format(time.DateOnly), ""
	for until := range b.CarriedUntil {
		if until > key && (next == "" || until < next) {
			next = until
		}
	}
	if next == "" {
		return domain.CarriedOver{}, false, false
	}
	was = b.CarriedUntil[next]
	return was, was.Since.Format(time.DateOnly) <= key, true
}

// CarriesOn reports whether what is left in the period of a budget with a day, or missing from it, stays in the budget:
// Carries says it of today, and the past keeps what it was. Each figure of a period asks here.
func (in ViewInput) CarriesOn(b domain.Budget, day time.Time) bool {
	start, end := RangeOn(b, day, in.Period.WeekStart, in.Period.PayCycleAnchor)
	if _, carried, ended := carriedThen(b, start); ended {
		return carried
	}
	return in.Carries(b) && b.RolloverStart.Before(end) // From before it began to, nothing stayed in it.
}

// CarriedSince returns the first day of the first period from which a budget that carries over has something in the
// period that begins on current. When nobody recorded it, that is the period before, and assumed is true.
func CarriedSince(b domain.Budget, current time.Time, p ViewPeriod) (first time.Time, assumed bool) {
	first = b.RolloverStart
	if was, carried, _ := carriedThen(b, current); carried {
		first = was.Since
	}
	if assumed = first.IsZero(); assumed {
		first, _ = RangeBefore(b, current, p.WeekStart, p.PayCycleAnchor)
	}
	first, _ = RangeOn(b, first, p.WeekStart, p.PayCycleAnchor)
	if first.After(current) {
		first = current
	}
	return first, assumed
}

// carryPeriods is how many periods what is left stays in a budget, in the period that begins on a day. Zero is for good.
func carryPeriods(b domain.Budget, start time.Time) int {
	if was, carried, _ := carriedThen(b, start); carried {
		return was.CapPeriods
	}
	return b.RolloverCapPeriods
}

// StopCarry lets a budget carry no more money over from the period that contains day. It writes down how it did until then, so
// that the periods before keep what they had and left. was is the budget before the change.
func StopCarry(b, was domain.Budget, day time.Time, weekStart time.Weekday, payAnchor time.Time) domain.Budget {
	start, _ := RangeOn(b, day, weekStart, payAnchor)
	b.CarriedUntil = carriedBefore(b, start)
	if dateutil.DayStart(b.RolloverStart).Before(start) {
		b.CarriedUntil[start.Format(time.DateOnly)] = domain.CarriedOver{Since: b.RolloverStart, CapPeriods: was.RolloverCapPeriods}
	}
	return withoutEmptyCarry(b)
}

// resumeCarry returns the day from which a budget carries over that begins to on the first day of a period. When it stopped only in
// this period, it goes on as if it had not.
func resumeCarry(b domain.Budget, start time.Time) (domain.Budget, time.Time) {
	since := start
	if was, stopped := b.CarriedUntil[start.Format(time.DateOnly)]; stopped {
		since = was.Since
	}
	b.CarriedUntil = carriedBefore(b, start)
	return withoutEmptyCarry(b), since
}

// carriedBefore returns a copy of what is written down of the time before a day.
func carriedBefore(b domain.Budget, start time.Time) map[string]domain.CarriedOver {
	key, out := start.Format(time.DateOnly), make(map[string]domain.CarriedOver, len(b.CarriedUntil)+1)
	maps.Copy(out, b.CarriedUntil)
	maps.DeleteFunc(out, func(until string, _ domain.CarriedOver) bool { return until >= key })
	return out
}

func withoutEmptyCarry(b domain.Budget) domain.Budget {
	if len(b.CarriedUntil) == 0 {
		b.CarriedUntil = nil
	}
	return b
}
