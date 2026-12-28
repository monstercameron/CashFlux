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
// the next one. It is done too when nothing is owed, before its day and after it.
//
// A due date asks for the payment that is saved for the debt, or for the amount of the bill that the
// household has for it, each as it was on that day. When the bill is higher, the smallest payment of the lender
// leaves it open; Met reports that one.
//
// It is about the payment of the debt: what a bill for something on top asks for is no part of it.
//
// Household.Done knows in addition what the app books by itself; everybody asks that one.
func (p *Payments) Done(due time.Time) (bool, error) {
	due = dateutil.CalendarDayUTC(due)
	m, err := p.month(due)
	if err != nil || m.paidByHand() {
		return err == nil, err
	}
	if p.known && p.owed <= 0 {
		return true, nil
	}
	got, err := p.given(due)
	if err != nil {
		return false, err
	}
	for k := range m.asks {
		if !m.asks[k].extra && !m.asks[k].marked && !p.pays(due, got.part(k), m.asks[k].amount) {
			return false, nil
		}
	}
	return true, nil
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
// household pays the debt, that of the bill it has for it, or else that of the debt.
func (p *Payments) PaidFor(due time.Time) (money.Money, error) {
	paid, err := p.given(due)
	if err != nil {
		return money.Money{}, err
	}
	m, err := p.month(dateutil.CalendarDayUTC(due))
	if err != nil || len(m.asks) > 1 {
		return money.New(paid.own, p.account.Currency), err
	}
	code := m.asks[0].amount.Currency
	return money.New(paid.part(0).in(code), code), nil
}

// PaidToward is PaidFor in the currency of the debt.
func (p *Payments) PaidToward(due time.Time) (int64, error) {
	paid, err := p.given(due)
	return paid.own, err
}

func (p *Payments) given(due time.Time) (monthShare, error) {
	alloc, err := p.allocate()
	if err != nil {
		return monthShare{}, err
	}
	return alloc[dateutil.CalendarDayUTC(due)], nil
}

// part is what one due date of the month got.
func (s monthShare) part(k int) share {
	if k < len(s.parts) {
		return s.parts[k]
	}
	return share{}
}

// next is the due date after another one.
func (p *Payments) next(due time.Time) time.Time {
	return bills.NextDue(dayOf(p.account), due.AddDate(0, 0, 1))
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

// settledLater reports whether a due date of a month was settled with a payment when the next one was due by then.
func (p *Payments) settledLater(due time.Time) (bool, error) {
	m, err := p.month(due)
	if err != nil {
		return false, err
	}
	if !slices.ContainsFunc(m.asks, func(a ask) bool { return a.marked && !a.on.IsZero() }) {
		return false, nil
	}
	after, err := p.month(p.next(due))
	return err == nil && slices.ContainsFunc(m.asks, func(a ask) bool {
		return a.settledLater(a.on, p.account.ID, after) && slices.ContainsFunc(p.moves, func(m move) bool {
			_, isNamed := p.names[m.id]
			return m.pay > 0 && !isNamed && m.day.Equal(a.on)
		})
	}), err
}

// paidOnDay reports whether there is a payment of a day, or one that the app booked for a due date.
func (p *Payments) paidOnDay(asks ask, day time.Time) bool {
	return !day.IsZero() && slices.ContainsFunc(p.moves, func(m move) bool {
		booked, isNamed := p.names[m.id]
		return m.pay > 0 && (m.day.Equal(day) && !isNamed || isNamed && booked == bookedFor{asks.bill, asks.named})
	})
}
