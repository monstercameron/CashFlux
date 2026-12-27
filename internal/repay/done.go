// SPDX-License-Identifier: MIT

package repay

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Done reports whether nothing is left to pay for a due date: somebody marked it as paid, or at least what
// it asks for was given to it, together or in parts. When nothing is saved for the debt, any payment given
// to it will do. Money is given once, oldest first: money arriving in the overlap zone before the next
// due date first makes up what is still missing for the previous due date, and only the rest counts for
// the next one. From today on it is done too when nothing is owed.
//
// A due date asks for the payment that is saved for the debt, or for the amount of the bill that the
// household has for it, each as it was on that day. When the bill is higher, the smallest payment of the lender
// leaves it open; Met reports that one.
//
// Household.Done knows in addition what the app books by itself; everybody asks that one.
func (p *Payments) Done(due time.Time) (bool, error) {
	due = dateutil.CalendarDayUTC(due)
	if p.settled != nil {
		if marked, err := p.settled(due); err != nil || marked {
			return marked, err
		}
	}
	if p.known && p.owed <= 0 && !due.Before(p.today) {
		return true, nil
	}
	paid, err := p.given(due)
	return p.pays(due, paid, p.asks(due)), err
}

// Met reports whether a due date is Done, or got at least the payment that is saved for the debt.
func (p *Payments) Met(due time.Time) (bool, error) {
	if done, err := p.Done(due); err != nil || done {
		return done, err
	}
	paid, err := p.given(due)
	return paid.own > 0 && paid.own >= p.least(due), err
}

// PaidFor returns how much money was given to a due date under the once-per-cent oldest-first
// assignment, including any late payment before the next due date. It is in the currency in which the
// household pays the debt: that of the bill it has for it, or else that of the debt.
func (p *Payments) PaidFor(due time.Time) (money.Money, error) {
	paid, err := p.given(due)
	code := p.asks(due).Currency
	return money.New(paid.in(code), code), err
}

// PaidToward is PaidFor in the currency of the debt.
func (p *Payments) PaidToward(due time.Time) (int64, error) {
	paid, err := p.given(due)
	return paid.own, err
}

func (p *Payments) given(due time.Time) (paymentShare, error) {
	alloc, err := p.allocate()
	if err != nil {
		return paymentShare{}, err
	}
	return alloc[dateutil.CalendarDayUTC(due)], nil
}

// next is the due date after another one.
func (p *Payments) next(due time.Time) time.Time {
	return bills.NextDue(dayOf(p.account), due.AddDate(0, 0, 1))
}

// lastPaid returns the day of the last payment that was given to a due date, or zero.
func (p *Payments) lastPaid(due time.Time) (time.Time, error) {
	alloc, err := p.allocate()
	return alloc[dateutil.CalendarDayUTC(due)].last, err
}

// PaidOn returns the day on which the money given to a due date reached the one saved for the debt,
// counting only money inside the days on which On counts it. It is zero when it did not, also when
// somebody marked it as paid.
func (p *Payments) PaidOn(due time.Time) (time.Time, error) {
	due = dateutil.CalendarDayUTC(due)
	alloc, err := p.allocate()
	if err != nil {
		return time.Time{}, err
	}
	return alloc[due].paidOn, nil
}

// paidLater returns the day of the payment with which a due date was settled when the next one was due by then, and
// zero for any other.
func (p *Payments) paidLater(due time.Time) (time.Time, error) {
	if p.settled == nil || p.dealtOn == nil {
		return time.Time{}, nil
	}
	if marked, err := p.settled(due); err != nil || !marked {
		return time.Time{}, err
	}
	on, err := p.dealtOn(due)
	if err != nil || on.Before(p.next(due)) || !slices.ContainsFunc(p.moves, func(m move) bool {
		_, isNamed := p.names[m.id]
		return m.pay > 0 && !isNamed && m.day.Equal(on)
	}) {
		return time.Time{}, err
	}
	return on, nil
}

// paidOnDay reports whether there is a payment of a day, or one that the app booked for a due date.
func (p *Payments) paidOnDay(due, day time.Time) bool {
	return !day.IsZero() && slices.ContainsFunc(p.moves, func(m move) bool {
		named, isNamed := p.names[m.id]
		return m.pay > 0 && (m.day.Equal(day) && !isNamed || isNamed && named.Equal(due))
	})
}
