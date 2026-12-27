// SPDX-License-Identifier: MIT

package repay

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/money"
)

type paymentShare struct {
	paid   int64
	paidOn time.Time
	last   time.Time // the day of the last payment that was given to it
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
	for back, n := previous(dueDay, d), 0; n < longBehind; back, n = previous(dueDay, back), n+1 {
		if on, err := p.paidLater(back); err != nil {
			return nil, err
		} else if !on.IsZero() {
			d = back
		}
	}
	dLast := bills.NextDue(dueDay, lastPay)

	out := make(map[time.Time]paymentShare)
	payIdx := 0
	for payIdx < len(moves) && moves[payIdx].day.Before(d) {
		payIdx++
	}
	inIdx := 0

	var curTotal, curInWin int64
	var curPaidOn, curLast time.Time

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
			curLast = later(curLast, m.day)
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
			curLast = later(curLast, m.day)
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
			curLast = later(curLast, m.day)
			if curTotal, err = money.Add(curTotal, m.pay); err != nil {
				return nil, err
			}
		}

		// Band 3: [opens(nextDue), nextDue - 1] — overlap zone of nextDue.
		var nextTotal, nextInWin int64
		var nextPaidOn, nextLast time.Time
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
					curLast = later(curLast, m.day)
					if curTotal, err = money.Add(curTotal, forPrev); err != nil {
						return nil, err
					}
				}
				if forNext > 0 {
					nextLast = m.day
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

		// Money of the day on which d was settled, when the next one was due already. Without this it would count
		// for the due date in whose days it came, and one payment would settle two.
		on, err := p.paidLater(d)
		if err != nil {
			return nil, err
		}
		for i := payIdx; !on.IsZero() && i < len(moves) && !moves[i].day.After(on) && curTotal < p.comesTo(); i++ {
			if m := &moves[i]; alone(*m) && m.day.Equal(on) {
				part := min(m.pay, p.comesTo()-curTotal)
				m.pay -= part
				curTotal += part // at most what the due date asks for
				curLast = later(curLast, on)
			}
		}

		if curTotal > 0 || !curPaidOn.IsZero() {
			out[d] = paymentShare{paid: curTotal, paidOn: curPaidOn, last: curLast}
		}
		curTotal, curInWin, curPaidOn, curLast = nextTotal, nextInWin, nextPaidOn, nextLast
		d = nextDue
	}
	if curTotal > 0 || !curPaidOn.IsZero() {
		out[d] = paymentShare{paid: curTotal, paidOn: curPaidOn, last: curLast}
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
// the last one. It asks for what the bill comes to now, since nobody knows what it came to then. When there was
// no payment on that day it was paid otherwise. All money is free for the next due date then, so that marking one
// ends a shift.
//
// One before the bill of the household begins, or that it passed over, is listed nowhere. A payment from before
// the bill was added is for it when it got none and the next due date is not nearer: somebody who pays on the
// 10th what is due on the 15th was not 26 days late. What is paid later is ahead for the next one.
//
// formal/recurring/Rest.tla specifies what is left of a bill that is paid in parts, late or ahead.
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
	if before && marked {
		target = p.comesTo()
	}
	if target == 0 && given > 0 || target > 0 && given >= target {
		return 0, false, until, nil
	}
	unlisted := before && !marked
	if unlisted {
		target = p.comesTo()
		until = due.AddDate(0, 0, dateutil.DaysBetween(due, p.next(due))/2)
		if added := p.bill.added.AddDate(0, 0, -1); !p.bill.added.IsZero() && added.Before(until) {
			until = added
		}
	}
	hasKnownDue := !p.knownFrom.IsZero() && !due.Before(p.knownFrom)
	if given == 0 && !hasKnownDue && !marked && !unlisted && (p.first.IsZero() || !p.first.Before(from)) {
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

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// longBehind is how many due dates before the first payment are looked at for one that it settled.
const longBehind = 24

// comesTo is what a due date asks for now, for one that was dealt with and whose bill went on since.
func (p *Payments) comesTo() int64 {
	if p.bill != nil {
		return p.bill.amount.Amount
	}
	return p.least()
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
	if err != nil || on.Before(p.next(due)) || !slices.ContainsFunc(p.counted(), func(m move) bool {
		_, isNamed := p.names[m.id]
		return m.pay > 0 && !isNamed && m.day.Equal(on)
	}) {
		return time.Time{}, err
	}
	return on, nil
}

// paidOnDay reports whether there is a payment of a day, or one that the app booked for a due date.
func (p *Payments) paidOnDay(due, day time.Time) bool {
	return !day.IsZero() && slices.ContainsFunc(p.counted(), func(m move) bool {
		named, isNamed := p.names[m.id]
		return m.pay > 0 && (m.day.Equal(day) && !isNamed || isNamed && named.Equal(due))
	})
}
