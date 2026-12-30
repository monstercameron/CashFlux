// SPDX-License-Identifier: MIT

package budgeting

import (
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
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
	if !b.EndedOn.IsZero() {
		if end := in(dateutil.CalendarDayUTC(b.EndedOn)); end.Before(coveredEnd) {
			coveredEnd = end
		}
		if !coveredEnd.After(start) {
			return nil
		}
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

// RaiseInWindow returns how much of what was added to one period of a budget, taken from it or carried into it belongs to
// the days from one day to before another, in the main currency, or in that of the budget when there is no exchange
// rate for it. It counts as the limit of the period does in the plan of a month: every month has the same
// part of a year, and the days of a month have equal parts of that. A period that was cut short has its limit for its
// days, but all that was added to it, so that counts for as many days as a whole one has.
func RaiseInWindow(b domain.Budget, by money.Money, start, end, from, to time.Time, rates currency.Rates) (money.Money, error) {
	active, begun := ActiveRange(b, start, end)
	if !begun {
		active = start
	}
	perYear, err := periodsPerYear(RhythmOn(b, active))
	if err != nil {
		return money.Money{}, err
	}
	parts := 0
	day := latest(dateutil.CalendarDayUTC(active), dateutil.CalendarDayUTC(from))
	until := earliest(dateutil.CalendarDayUTC(end), dateutil.CalendarDayUTC(to))
	for day.Before(until) {
		month := dateutil.MonthStart(day)
		next := dateutil.AddMonths(month, 1)
		parts += dateutil.DaysBetween(day, earliest(next, until)) * (monthParts / dateutil.DaysBetween(month, next))
		day = next
	}
	days, whole := dateutil.DaysBetween(active, end), wholeDays(b, start, end)
	share, err := money.NewRate(int64(perYear)*int64(whole)*int64(parts), 12*int64(days)*monthParts)
	if err != nil {
		return money.Money{}, err
	}
	if worth, err := rates.Worth(by.Currency, rates.Base); err == nil && by.Currency != "" {
		share, by.Currency = share.Mul(worth), rates.Base
	}
	amount, err := share.Of(by.Amount, money.RoundHalfAwayFromZero)
	return money.New(amount, by.Currency), err
}

func earliest(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
