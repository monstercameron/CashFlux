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
// from zero) when ActiveStart falls after start.
type PeriodWindow struct {
	Active      bool
	ActiveStart time.Time
	Base        money.Money
}

// ActiveOn reports whether a budget is active on day: true when EffectiveFrom
// is unset or when day's calendar date is on or after EffectiveFrom.
func ActiveOn(b domain.Budget, day time.Time) bool {
	if b.EffectiveFrom.IsZero() {
		return true
	}
	return !dateutil.CalendarDayUTC(day).Before(dateutil.CalendarDayUTC(b.EffectiveFrom))
}

// ActiveRange clips [start, end) to the portion on or after b.EffectiveFrom.
// It returns (end, false) when the window is empty or ends on or before
// EffectiveFrom, and (max(start, effDay), true) otherwise, preserving start's
// location.
func ActiveRange(b domain.Budget, start, end time.Time) (activeStart time.Time, active bool) {
	if !end.After(start) {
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
	startUTC := dateutil.CalendarDayUTC(start)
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

// ProrateForRange scales amount by the share of calendar days in [start, end)
// that fall in [activeStart, end), rounded half away from zero.
func ProrateForRange(amount money.Money, start, end, activeStart time.Time) (money.Money, error) {
	if !activeStart.After(start) {
		return amount, nil
	}
	if !activeStart.Before(end) {
		return money.Zero(amount.Currency), nil
	}
	periodDays := int64(dateutil.DaysBetween(start, end))
	activeDays := int64(dateutil.DaysBetween(activeStart, end))
	if periodDays <= 0 || activeDays <= 0 {
		return money.Zero(amount.Currency), nil
	}
	if activeDays >= periodDays {
		return amount, nil
	}
	scaled, err := money.MulDiv(amount.Amount, activeDays, periodDays, money.RoundHalfAwayFromZero)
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
// only spending from ActiveStart onward counts against it.
func ActivePeriod(b domain.Budget, start, end time.Time) (PeriodWindow, error) {
	activeStart, active := ActiveRange(b, start, end)
	if !active {
		return PeriodWindow{Active: false, ActiveStart: end, Base: money.Zero(b.Limit.Currency)}, nil
	}
	base, err := BudgetBaseAt(b, activeStart)
	if err != nil {
		return PeriodWindow{}, err
	}
	prorated, err := ProrateForRange(base, start, end, activeStart)
	if err != nil {
		return PeriodWindow{}, err
	}
	return PeriodWindow{Active: true, ActiveStart: activeStart, Base: prorated}, nil
}
