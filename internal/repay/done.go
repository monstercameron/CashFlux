// SPDX-License-Identifier: MIT

package repay

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
)

type paymentShare struct {
	paid   int64
	paidOn time.Time
}

// Done reports whether nothing is left to pay for a due date: somebody marked it as paid, or at least what
// it asks for was given to it, together or in parts. When nothing is saved for the debt, any payment given
// to it will do. Money is given once, oldest first: money arriving in the overlap zone before the next
// due date first makes up what is still missing for the previous due date, and only the rest counts for
// the next one. From today on it is done too when nothing is owed.
//
// A due date asks for the payment that is saved for the debt, or for the amount of the bill that the
// household has for it. When that is higher, the smallest payment of the lender leaves the bill open;
// Met reports that one.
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
	return paid > 0 && paid >= p.asks(due), err
}

// Met reports whether a due date is Done, or got at least the payment that is saved for the debt.
func (p *Payments) Met(due time.Time) (bool, error) {
	if done, err := p.Done(due); err != nil || done {
		return done, err
	}
	paid, err := p.given(due)
	return paid > 0 && paid >= p.least(), err
}

// PaidFor returns how much money was given to a due date under the once-per-cent oldest-first
// assignment, including any late payment before the next due date. It is in the currency in which the
// household pays the debt: that of the bill it has for it, or else that of the debt.
func (p *Payments) PaidFor(due time.Time) (money.Money, error) {
	paid, err := p.given(due)
	return money.New(paid, p.currency()), err
}

func (p *Payments) given(due time.Time) (int64, error) {
	alloc, err := p.allocate()
	if err != nil {
		return 0, err
	}
	return alloc[dateutil.CalendarDayUTC(due)].paid, nil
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

// allocate assigns incoming payments once, oldest first, in a single pass over sorted moves and
// caches the result on p.
//
// Between consecutive due dates d(k) and d(k+1), days partition into three disjoint bands:
//  1. [d(k), d(k)+GraceDays]: exclusively for d(k), inside On(d(k)) (eligible for PaidOn).
//  2. [d(k)+GraceDays+1, opens(d(k+1))-1]: exclusively for d(k), late (not eligible for PaidOn).
//  3. [opens(d(k+1)), d(k+1)-1]: overlap zone — fills what is still missing for d(k) first (late,
//     not eligible for PaidOn), and only the remainder goes to d(k+1) (eligible for PaidOn).
//
// A payment that the app booked for a due date is given to that one, whenever it was made.
func (p *Payments) allocate() (map[time.Time]paymentShare, error) {
	p.allocMu.Lock()
	defer p.allocMu.Unlock()
	if p.allocReady {
		return p.alloc, nil
	}
	var firstPay, lastPay time.Time
	named := map[time.Time][]move{}
	for _, m := range p.counted() {
		if m.pay <= 0 {
			continue
		}
		if due, ok := p.names[m.id]; ok {
			named[due] = append(named[due], m)
			m.day = due
		}
		if firstPay.IsZero() || m.day.Before(firstPay) {
			firstPay = m.day
		}
		if lastPay.IsZero() || m.day.After(lastPay) {
			lastPay = m.day
		}
	}
	if firstPay.IsZero() {
		p.allocReady = true
		return nil, nil
	}
	moves := slices.Clone(p.counted())
	slices.SortStableFunc(moves, func(a, b move) int { return a.day.Compare(b.day) })
	suffixIn := make([]int64, len(moves)+1)
	for i := len(moves) - 1; i >= 0; i-- {
		var err error
		if suffixIn[i], err = money.Add(suffixIn[i+1], moves[i].in); err != nil {
			return nil, err
		}
	}

	dueDay := dayOf(p.account)
	least := p.least()
	d := previous(dueDay, bills.NextDue(dueDay, firstPay))
	dLast := bills.NextDue(dueDay, lastPay)

	out := make(map[time.Time]paymentShare)
	payIdx := 0
	for payIdx < len(moves) && moves[payIdx].day.Before(d) {
		payIdx++
	}
	inIdx := 0

	var curTotal, curInWin int64
	var curPaidOn time.Time

	// alone reports whether a move is a payment that says nothing about its due date.
	alone := func(m move) bool {
		_, isNamed := p.names[m.id]
		return m.pay > 0 && !isNamed
	}
	for !d.After(dLast) {
		nextDue := p.next(d)
		target := p.asks(d)
		graceEnd := d.AddDate(0, 0, GraceDays)
		nextOpens := p.opens(nextDue)

		for _, m := range named[d] {
			var err error
			if curTotal, err = money.Add(curTotal, m.pay); err != nil {
				return nil, err
			}
			if m.day.Before(p.opens(d)) || m.day.After(graceEnd) {
				continue
			}
			if curInWin, err = money.Add(curInWin, m.pay); err != nil {
				return nil, err
			}
			if curPaidOn.IsZero() && curInWin >= least {
				curPaidOn = m.day
			}
		}

		// Band 1: [d, d + GraceDays] — exclusively for d, inside On(d).
		for payIdx < len(moves) && !moves[payIdx].day.After(graceEnd) {
			m := moves[payIdx]
			payIdx++
			if !alone(m) {
				continue
			}
			var err error
			if curTotal, err = money.Add(curTotal, m.pay); err != nil {
				return nil, err
			}
			if curInWin, err = money.Add(curInWin, m.pay); err != nil {
				return nil, err
			}
			if curPaidOn.IsZero() && curInWin >= least {
				curPaidOn = m.day
			}
		}

		// Band 2: [d + GraceDays + 1, opens(nextDue) - 1] — exclusively for d, late.
		for payIdx < len(moves) && moves[payIdx].day.Before(nextOpens) {
			m := moves[payIdx]
			payIdx++
			if !alone(m) {
				continue
			}
			var err error
			if curTotal, err = money.Add(curTotal, m.pay); err != nil {
				return nil, err
			}
		}

		// Band 3: [opens(nextDue), nextDue - 1] — overlap zone of nextDue.
		var nextTotal, nextInWin int64
		var nextPaidOn time.Time
		zEnd := payIdx
		hasZonePay := false
		for zEnd < len(moves) && moves[zEnd].day.Before(nextDue) {
			if alone(moves[zEnd]) {
				hasZonePay = true
			}
			zEnd++
		}
		if hasZonePay {
			upTo, wantsPrev, until, err := p.wantsLate(d, curTotal, target, moves, suffixIn, &inIdx)
			if err != nil {
				return nil, err
			}
			for ; payIdx < zEnd; payIdx++ {
				m := moves[payIdx]
				if !alone(m) {
					continue
				}
				var forPrev int64
				if wantsPrev && (until.IsZero() || !m.day.After(until)) {
					if upTo == 0 {
						if curTotal == 0 {
							forPrev = m.pay
						}
					} else if curTotal < upTo {
						forPrev = min(m.pay, upTo-curTotal)
					}
				}
				forNext := m.pay - forPrev
				if forPrev > 0 {
					if curTotal, err = money.Add(curTotal, forPrev); err != nil {
						return nil, err
					}
				}
				if forNext > 0 {
					if nextTotal, err = money.Add(nextTotal, forNext); err != nil {
						return nil, err
					}
					if nextInWin, err = money.Add(nextInWin, forNext); err != nil {
						return nil, err
					}
					if nextPaidOn.IsZero() && nextInWin >= least {
						nextPaidOn = m.day
					}
				}
			}
		} else {
			payIdx = zEnd
		}

		if curTotal > 0 || !curPaidOn.IsZero() {
			out[d] = paymentShare{paid: curTotal, paidOn: curPaidOn}
		}
		curTotal, curInWin, curPaidOn = nextTotal, nextInWin, nextPaidOn
		d = nextDue
	}
	if curTotal > 0 || !curPaidOn.IsZero() {
		out[d] = paymentShare{paid: curTotal, paidOn: curPaidOn}
	}
	p.alloc = out
	p.allocReady = true
	return out, nil
}

// wantsLate reports whether due still needs late money from the overlap zone before the next due
// date, and up to which day when that is limited. Nothing is missing when it is already met, unjudged
// because records start too late, or nothing was owed when its window opened. One that was marked as paid
// with a payment, by the app or by a person on the day of one, gets the money up to that day, because that is
// what paid it: without it a late payment paid its own due date and the next one, and so did the parts before
// the last one. It asks for what the bill comes to now, since nobody knows what it came to then. When there was no payment on that day it was paid otherwise. All money is free for the next due
// date then, so that marking one ends a shift. One before the bill of the household begins, or that it passed
// over, is listed nowhere, so money for it would be lost from sight.
func (p *Payments) wantsLate(due time.Time, given, target int64, moves []move, suffixIn []int64, inIdx *int) (upTo int64, wants bool, until time.Time, err error) {
	from := p.opens(due)
	marked := false
	if p.settled != nil {
		if marked, err = p.settled(due); err != nil {
			return 0, false, until, err
		}
		if marked && p.dealtOn != nil {
			if until, err = p.dealtOn(due); err != nil {
				return 0, false, until, err
			}
		}
		if marked && !p.paidOnDay(due, until) {
			return 0, false, until, nil
		}
	}
	before := p.bill != nil && Months(p.bill.from, due) < 0
	switch {
	case before && !marked:
		return 0, false, until, nil
	case before:
		target = p.bill.amount.Amount
	}
	if target == 0 && given > 0 || target > 0 && given >= target {
		return 0, false, until, nil
	}
	hasKnownDue := !p.knownFrom.IsZero() && !due.Before(p.knownFrom)
	if given == 0 && !hasKnownDue && !marked && (p.first.IsZero() || !p.first.Before(from)) {
		return 0, false, until, nil
	}
	for *inIdx < len(moves) && moves[*inIdx].day.Before(from) {
		*inIdx++
	}
	if p.known {
		owedThen, err := money.Add(p.owed, suffixIn[*inIdx])
		if err != nil {
			return 0, false, until, err
		}
		if owedThen <= 0 {
			return 0, false, until, nil
		}
	}
	return target, true, until, nil
}

// paidOnDay reports whether there is a payment of a day, or one that the app booked for a due date.
func (p *Payments) paidOnDay(due, day time.Time) bool {
	return !day.IsZero() && slices.ContainsFunc(p.counted(), func(m move) bool {
		named, isNamed := p.names[m.id]
		return m.pay > 0 && (m.day.Equal(day) && !isNamed || isNamed && named.Equal(due))
	})
}

// LaterPlan is Later, also returning the schedule without an extra payment.
func LaterPlan(account domain.Account, stated, includes int64, first time.Time, day int) (Terms, payoff.Schedule, error) {
	out, plan, _, err := later(account, stated, includes, first, day, true)
	return out, plan, err
}

// LaterSummary is Later, also returning the payoff summary without allocating per-month schedule rows.
func LaterSummary(account domain.Account, stated, includes int64, first time.Time, day int) (Terms, payoff.Summary, error) {
	out, _, sum, err := later(account, stated, includes, first, day, false)
	return out, sum, err
}

func later(account domain.Account, stated, includes int64, first time.Time, day int, keepRows bool) (Terms, payoff.Schedule, payoff.Summary, error) {
	now, _, err := OfSummary(account, stated, includes, first, day)
	if err != nil || now.Owed == 0 {
		return now, payoff.Schedule{}, payoff.Summary{}, err
	}
	passed, err := Interest(now.Owed, now.APR, 1)
	if err != nil {
		return Terms{}, payoff.Schedule{}, payoff.Summary{}, err
	}
	next, _ := Next(domain.Account{DueDayOfMonth: day}, first)
	return with(account, stated, includes, next, day, passed, keepRows)
}

// Later returns the terms of a debt whose payment on first was made already: they begin a month later, and
// the interest of the month between is owed on top. The arguments are those of Of.
func Later(account domain.Account, stated, includes int64, first time.Time, day int) (Terms, error) {
	out, _, err := LaterSummary(account, stated, includes, first, day)
	return out, err
}
