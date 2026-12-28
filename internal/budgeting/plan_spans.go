// SPDX-License-Identifier: MIT

package budgeting

import (
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// PlanSpan is a contiguous date range [Start, End) within a month over which a
// budget's base limit stays constant, with LimitAt naming the day used to look
// that limit up.
type PlanSpan struct {
	Start, End, LimitAt time.Time
}

// PlanLimitSpans splits [coveredStart, coveredEnd) at each change of a budget's rhythm and, while it has periods
// shorter than a month (weekly, biweekly, semimonthly), of its amount, after clipping the window to
// [EffectiveFrom, coveredEnd) via ActiveRange. While it has periods of a month or longer the rest is a single span
// whose LimitAt is monthStart, advanced to the day on which the budget or the rhythm began.
func PlanLimitSpans(b domain.Budget, monthStart, coveredStart, coveredEnd time.Time) []PlanSpan {
	start, active := ActiveRange(b, coveredStart, coveredEnd)
	if !active {
		return nil
	}
	in := func(day time.Time) time.Time {
		return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, monthStart.Location())
	}
	limitAt, ends := monthStart, []time.Time{}
	if !b.EffectiveFrom.IsZero() {
		limitAt = latest(limitAt, in(dateutil.CalendarDayUTC(b.EffectiveFrom)))
	}
	for _, change := range rhythmChanges(b) {
		switch at := in(change); {
		case !at.After(start):
			limitAt = latest(limitAt, at)
		case at.Before(coveredEnd):
			ends = append(ends, at)
		}
	}
	var out []PlanSpan
	for _, end := range append(ends, coveredEnd) {
		switch RhythmOn(b, start) {
		case domain.PeriodWeekly, domain.PeriodBiweekly, domain.PeriodSemimonthly:
			out = append(out, amountSpans(b, start, end)...)
		default:
			out = append(out, PlanSpan{Start: start, End: end, LimitAt: limitAt})
		}
		start, limitAt = end, end
	}
	return out
}

// amountSpans splits the days from start to before end at each change of a budget's amount.
func amountSpans(b domain.Budget, start, end time.Time) []PlanSpan {
	var out []PlanSpan
	for _, key := range slices.Sorted(maps.Keys(b.LimitHistory)) {
		day, err := time.Parse(time.DateOnly, key)
		if err != nil {
			continue
		}
		cut := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, start.Location())
		if !cut.After(start) || !cut.Before(end) || sameAmount(b, start, cut) {
			continue // A note of the same amount splits nothing, or the parts would round to another cent.
		}
		out = append(out, PlanSpan{Start: start, End: cut, LimitAt: start})
		start = cut
	}
	return append(out, PlanSpan{Start: start, End: end, LimitAt: start})
}

// sameAmount reports that a budget allows the same amount on both days.
func sameAmount(b domain.Budget, one, other time.Time) bool {
	first, err := BudgetBaseAt(b, one)
	if err != nil {
		return false
	}
	second, err := BudgetBaseAt(b, other)
	return err == nil && first == second
}
