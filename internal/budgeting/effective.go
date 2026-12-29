// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// PeriodWindow is a budget's active portion of a calendar window [start, end).
// When Active is false, EffectiveFrom is on or after end (ActiveStart equals
// end and Base is zero). When Active is true, ActiveStart is max(start,
// EffectiveFrom) on the calendar-day grid, and Base is the budget's standing
// limit at ActiveStart prorated by activeDays / periodDays (rounded half away
// from zero) when ActiveStart falls after start. Whole is that limit before it
// is prorated: what a whole period has.
type PeriodWindow struct {
	Active      bool
	ActiveStart time.Time
	Base, Whole money.Money
}

// ActiveOn reports whether a budget is active on day: true when EffectiveFrom
// is unset or when day's calendar date is on or after EffectiveFrom, and before
// EndedOn when set.
func ActiveOn(b domain.Budget, day time.Time) bool {
	d := dateutil.CalendarDayUTC(day)
	if !b.EndedOn.IsZero() && !d.Before(dateutil.CalendarDayUTC(b.EndedOn)) {
		return false
	}
	if b.EffectiveFrom.IsZero() {
		return true
	}
	return !d.Before(dateutil.CalendarDayUTC(b.EffectiveFrom))
}

// ActiveRange clips [start, end) to the portion on or after b.EffectiveFrom
// and before b.EndedOn. It returns (end, false) when the window is empty, ends
// on or before EffectiveFrom, or starts on or after EndedOn, and
// (max(start, effDay), true) otherwise, preserving start's location.
func ActiveRange(b domain.Budget, start, end time.Time) (activeStart time.Time, active bool) {
	if !end.After(start) {
		return end, false
	}
	startUTC := dateutil.CalendarDayUTC(start)
	if !b.EndedOn.IsZero() && !startUTC.Before(dateutil.CalendarDayUTC(b.EndedOn)) {
		return end, false
	}
	if b.EffectiveFrom.IsZero() {
		return start, true
	}
	effUTC := dateutil.CalendarDayUTC(b.EffectiveFrom)
	endUTC := dateutil.CalendarDayUTC(end)
	if !effUTC.Before(endUTC) {
		return end, false
	}
	if effUTC.After(startUTC) {
		return time.Date(effUTC.Year(), effUTC.Month(), effUTC.Day(), 0, 0, 0, 0, start.Location()), true
	}
	return start, true
}

// BaseInPeriod returns a budget's standing (unprorated) base limit for the
// period [start, end), or zero when the budget has not begun before end.
func BaseInPeriod(b domain.Budget, start, end time.Time) (money.Money, error) {
	activeStart, active := ActiveRange(b, start, end)
	if !active {
		return money.Zero(b.Limit.Currency), nil
	}
	return BudgetBaseAt(b, activeStart)
}

// prorate scales an amount for a whole period to some of its days, rounded half away from zero.
func prorate(amount money.Money, days, whole int) (money.Money, error) {
	if days >= whole {
		return amount, nil
	}
	scaled, err := money.MulDiv(amount.Amount, int64(max(0, days)), int64(whole), money.RoundHalfAwayFromZero)
	if err != nil {
		return money.Money{}, fmt.Errorf("prorate budget amount: %w", err)
	}
	return money.New(scaled, amount.Currency), nil
}

// ActivePeriod resolves a budget's active start day and prorated base limit for
// a period [start, end). Every reader (Budgets page and totals, year plan,
// MonthPlan, covering, closing, why over, Home, Reports, and Assistant) uses
// this single rule: the period in which a budget starts counts with the part of
// its base for the days from EffectiveFrom through the end of the period, and
// only spending from ActiveStart onward counts against it. The period in which it got
// another rhythm counts in the same way with the part for the days until then.
func ActivePeriod(b domain.Budget, start, end time.Time) (PeriodWindow, error) {
	activeStart, active := ActiveRange(b, start, end)
	if !active {
		none := money.Zero(b.Limit.Currency)
		return PeriodWindow{Active: false, ActiveStart: end, Base: none, Whole: none}, nil
	}
	amount, err := BudgetBaseAt(b, activeStart)
	if err != nil {
		return PeriodWindow{}, err
	}
	days, whole := dateutil.DaysBetween(activeStart, end), wholeDays(b, start, end)
	base, err := prorate(amount, days, whole)
	if err != nil {
		return PeriodWindow{}, err
	}
	return PeriodWindow{Active: true, ActiveStart: activeStart, Base: base, Whole: amount}, nil
}
