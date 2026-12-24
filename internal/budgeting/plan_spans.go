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
// dates for budgets shorter than a month (weekly, biweekly, semimonthly).
// Budgets of a month or longer keep a single span evaluated at monthStart.
func PlanLimitSpans(b domain.Budget, monthStart, coveredStart, coveredEnd time.Time) []PlanSpan {
	switch b.Period {
	case domain.PeriodWeekly, domain.PeriodBiweekly, domain.PeriodSemimonthly:
	default:
		return []PlanSpan{{Start: coveredStart, End: coveredEnd, LimitAt: monthStart}}
	}
	begins := dateutil.DayStart(b.EffectiveFrom)
	if !begins.IsZero() && !begins.Before(coveredEnd) {
		return []PlanSpan{{Start: coveredStart, End: coveredEnd, LimitAt: coveredStart}}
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
		if !begins.IsZero() && !d.After(begins) {
			continue
		}
		cuts = append(cuts, d)
	}
	slices.SortFunc(cuts, func(a, b time.Time) int { return a.Compare(b) })
	cuts = slices.CompactFunc(cuts, func(a, b time.Time) bool { return a.Equal(b) })
	out := make([]PlanSpan, 0, len(cuts)+1)
	cur := coveredStart
	for _, cut := range cuts {
		at := cur
		if !begins.IsZero() && begins.After(at) {
			at = begins
		}
		out = append(out, PlanSpan{Start: cur, End: cut, LimitAt: at})
		cur = cut
	}
	at := cur
	if !begins.IsZero() && begins.After(at) {
		at = begins
	}
	return append(out, PlanSpan{Start: cur, End: coveredEnd, LimitAt: at})
}
