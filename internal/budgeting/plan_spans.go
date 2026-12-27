// SPDX-License-Identifier: MIT

package budgeting

import (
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

// PlanLimitSpans splits [coveredStart, coveredEnd) at any LimitHistory change
// dates for budgets shorter than a month (weekly, biweekly, semimonthly), after
// clipping the window to [EffectiveFrom, coveredEnd) via ActiveRange. Budgets
// of a month or longer keep a single clipped span whose LimitAt is monthStart
// (advanced to EffectiveFrom when the budget starts mid-month).
func PlanLimitSpans(b domain.Budget, monthStart, coveredStart, coveredEnd time.Time) []PlanSpan {
	activeStart, active := ActiveRange(b, coveredStart, coveredEnd)
	if !active {
		return nil
	}
	coveredStart = activeStart
	switch b.Period {
	case domain.PeriodWeekly, domain.PeriodBiweekly, domain.PeriodSemimonthly:
	default:
		limitAt := monthStart
		if !b.EffectiveFrom.IsZero() {
			eff := dateutil.CalendarDayUTC(b.EffectiveFrom)
			effLocal := time.Date(eff.Year(), eff.Month(), eff.Day(), 0, 0, 0, 0, monthStart.Location())
			if effLocal.After(limitAt) {
				limitAt = effLocal
			}
		}
		return []PlanSpan{{Start: coveredStart, End: coveredEnd, LimitAt: limitAt}}
	}
	loc := coveredStart.Location()
	var cuts []time.Time
	for raw := range b.LimitHistory {
		parsed, err := time.Parse(time.DateOnly, raw)
		if err != nil {
			continue
		}
		d := time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, loc)
		if !d.After(coveredStart) || !d.Before(coveredEnd) {
			continue
		}
		cuts = append(cuts, d)
	}
	slices.SortFunc(cuts, func(a, b time.Time) int { return a.Compare(b) })
	cuts = slices.CompactFunc(cuts, func(a, b time.Time) bool { return a.Equal(b) })
	out := make([]PlanSpan, 0, len(cuts)+1)
	cur := coveredStart
	for _, cut := range cuts {
		if sameAmount(b, cur, cut) {
			continue // A note of the same amount splits nothing, or the parts would round to another cent.
		}
		out = append(out, PlanSpan{Start: cur, End: cut, LimitAt: cur})
		cur = cut
	}
	return append(out, PlanSpan{Start: cur, End: coveredEnd, LimitAt: cur})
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
