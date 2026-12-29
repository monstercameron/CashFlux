// SPDX-License-Identifier: MIT

package smoothing

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// FirstCycle returns what [start, end) puts aside for a spread bill whose spreading began on began
// and whose first due date on or after began is firstDue. Until the month of firstDue ends, the
// whole amount is shared across the calendar months from began's month through firstDue's month
// inclusive (adding up to amount to the smallest unit via money.Allocate). Partial months (weekly
// or biweekly budgets) split their month's share cumulatively so they add up to that month's share.
// After firstDue's month, it returns SetAside. Older records with zero began or firstDue fall back
// to SetAside.
func FirstCycle(amount money.Money, cadence domain.RecurringCadence, began, firstDue, start, end time.Time) (money.Money, error) {
	if cadence.Months() < 2 || !end.After(start) || !beforeCalendarDay(start, end) || amount.Amount == 0 {
		return money.Zero(amount.Currency), nil
	}
	if began.IsZero() || firstDue.IsZero() {
		return SetAside(amount, cadence, start, end)
	}
	firstMonth := time.Date(began.Year(), began.Month(), 1, 0, 0, 0, 0, time.UTC)
	dueMonth := time.Date(firstDue.Year(), firstDue.Month(), 1, 0, 0, 0, 0, time.UTC)
	months := (dueMonth.Year()-firstMonth.Year())*12 + int(dueMonth.Month()-firstMonth.Month()) + 1
	if months <= 0 || months >= cadence.Months() {
		return SetAside(amount, cadence, start, end)
	}
	catchEnd := time.Date(dueMonth.Year(), dueMonth.Month()+1, 1, 0, 0, 0, 0, time.UTC)
	if !start.Before(catchEnd) {
		return SetAside(amount, cadence, start, end)
	}
	weights := make([]int64, months)
	for i := range weights {
		weights[i] = 1
	}
	shares, err := money.Allocate(amount.Amount, weights)
	if err != nil {
		return money.Money{}, err
	}
	var total int64
	for segStart := start.UTC(); segStart.Before(end.UTC()); {
		monthStart := time.Date(segStart.Year(), segStart.Month(), 1, 0, 0, 0, 0, time.UTC)
		nextMonth := time.Date(segStart.Year(), segStart.Month()+1, 1, 0, 0, 0, 0, time.UTC)
		segEnd := nextMonth
		if end.UTC().Before(segEnd) {
			segEnd = end.UTC()
		}
		var part int64
		switch {
		case !segStart.Before(catchEnd):
			m, err := SetAside(amount, cadence, segStart, segEnd)
			if err != nil {
				return money.Money{}, err
			}
			part = m.Amount
		case segStart.Before(firstMonth):
			part = 0
		default:
			idx := (monthStart.Year()-firstMonth.Year())*12 + int(monthStart.Month()-firstMonth.Month())
			part, err = monthSegment(shares[idx], monthStart, nextMonth, segStart, segEnd)
			if err != nil {
				return money.Money{}, err
			}
		}
		total, err = money.Add(total, part)
		if err != nil {
			return money.Money{}, err
		}
		segStart = segEnd
	}
	return money.New(total, amount.Currency), nil
}

func monthSegment(monthShare int64, monthStart, nextMonth, segStart, segEnd time.Time) (int64, error) {
	if segStart.Equal(monthStart) && segEnd.Equal(nextMonth) {
		return monthShare, nil
	}
	inMonth := int64(nextMonth.AddDate(0, 0, -1).Day())
	d0 := int64(segStart.Day() - 1)
	d1 := inMonth
	if !segEnd.Equal(nextMonth) {
		d1 = int64(segEnd.Day() - 1)
	}
	p0, err := money.MulDiv(monthShare, d0, inMonth, money.RoundHalfAwayFromZero)
	if err != nil {
		return 0, err
	}
	p1, err := money.MulDiv(monthShare, d1, inMonth, money.RoundHalfAwayFromZero)
	if err != nil {
		return 0, err
	}
	return money.Sub(p1, p0)
}
