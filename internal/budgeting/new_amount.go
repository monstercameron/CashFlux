// SPDX-License-Identifier: MIT

package budgeting

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// AmountStart returns the first day from which a new amount for a day holds: that of the period with the day. A
// week or two weeks that began in the month before keep their amount, or the figures of that month would
// change, so the new one starts with the period after them.
func AmountStart(period domain.Period, day time.Time, weekStart time.Weekday, payAnchor time.Time) time.Time {
	start, end := PeriodRangeAnchored(period, day, weekStart, payAnchor)
	if (period == domain.PeriodWeekly || period == domain.PeriodBiweekly) && start.Format("2006-01") < day.Format("2006-01") {
		return end
	}
	return start
}

// StandingAmount returns the amount of a budget from AmountStart on, which is what a new one replaces.
func StandingAmount(b domain.Budget, day time.Time, weekStart time.Weekday, payAnchor time.Time) (money.Money, error) {
	start, end := PeriodRangeAnchored(b.Period, AmountStart(b.Period, day, weekStart, payAnchor), weekStart, payAnchor)
	return BaseInPeriod(b, start, end)
}

// AmountCounts returns the day from which NewAmount lets a new amount for a day count: the day itself, or the
// next period when the one with the day began in the month before and is not the one that runs now.
func AmountCounts(b domain.Budget, day, now time.Time, weekStart time.Weekday, payAnchor time.Time) time.Time {
	from := AmountStart(b.Period, day, weekStart, payAnchor)
	start, end := PeriodRangeAnchored(b.Period, day, weekStart, payAnchor)
	today := dateutil.CalendarDayUTC(now)
	if !from.After(start) || dateutil.InRange(today, start, end) && today.Format("2006-01") == day.Format("2006-01") && ActiveOn(b, today) {
		return day
	}
	return from
}

// NewAmount gives a budget another amount for good, for a day and what comes after it: from AmountStart on, see
// LimitFrom. When that skips the period that runs now, which began in the month before, that period gets the
// difference for itself alone. So what a person changes today holds today, and no figure of an earlier month
// changes. The period never ends up with less than nothing.
func NewAmount(b domain.Budget, amount int64, day, now time.Time, weekStart time.Weekday, payAnchor time.Time) (domain.Budget, error) {
	was, err := StandingAmount(b, day, weekStart, payAnchor)
	if err != nil {
		return domain.Budget{}, err
	}
	next, err := LimitFrom(b, amount, day, weekStart, payAnchor)
	if err != nil {
		return domain.Budget{}, err
	}
	start, end := PeriodRangeAnchored(b.Period, day, weekStart, payAnchor)
	if !AmountStart(b.Period, day, weekStart, payAnchor).After(start) || !AmountCounts(b, day, now, weekStart, payAnchor).Equal(day) {
		return next, nil
	}
	more, err := money.Sub(amount, was.Amount)
	if err != nil {
		return domain.Budget{}, err
	}
	window, err := ActivePeriod(b, start, end)
	if err != nil {
		return domain.Budget{}, err
	}
	has, err := money.Add(window.Base.Amount, b.PeriodBoost(start))
	if err != nil {
		return domain.Budget{}, err
	}
	return next.WithPeriodMoveChecked(start, max(more, min(-has, 0)))
}
