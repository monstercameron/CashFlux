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

// Done reports whether nothing is left to pay for a due date: somebody marked it as paid, or at least the
// payment saved for the debt was given to it, together or in parts. When none is saved, any payment given
// to it will do. Money is given once, oldest first: money arriving in the overlap zone before the next
// due date first makes up what is still missing for the previous due date, and only the rest counts for
// the next one. From today on it is done too when nothing is owed.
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
	paid, err := p.PaidFor(due)
	return paid > 0 && paid >= least(p.account), err
}

// PaidFor returns how much money was given to a due date under the once-per-cent oldest-first
// assignment, including any late payment before the next due date.
func (p *Payments) PaidFor(due time.Time) (int64, error) {
	due = dateutil.CalendarDayUTC(due)
	alloc, err := p.allocate()
	if err != nil {
		return 0, err
	}
	return alloc[due].paid, nil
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
func (p *Payments) allocate() (map[time.Time]paymentShare, error) {
	p.allocMu.Lock()
	defer p.allocMu.Unlock()
	if p.allocReady {
		return p.alloc, nil
	}
	var firstPay, lastPay time.Time
	for _, m := range p.moves {
		if m.pay <= 0 {
			continue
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
	moves := slices.Clone(p.moves)
	slices.SortStableFunc(moves, func(a, b move) int { return a.day.Compare(b.day) })
	suffixIn := make([]int64, len(moves)+1)
	for i := len(moves) - 1; i >= 0; i-- {
		var err error
		if suffixIn[i], err = money.Add(suffixIn[i+1], moves[i].in); err != nil {
			return nil, err
		}
	}

	dueDay := dayOf(p.account)
	target := least(p.account)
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

	for !d.After(dLast) {
		nextDue := p.next(d)
		graceEnd := d.AddDate(0, 0, GraceDays)
		nextOpens := p.opens(nextDue)

		// Band 1: [d, d + GraceDays] — exclusively for d, inside On(d).
		for payIdx < len(moves) && !moves[payIdx].day.After(graceEnd) {
			m := moves[payIdx]
			payIdx++
			if m.pay <= 0 {
				continue
			}
			var err error
			if curTotal, err = money.Add(curTotal, m.pay); err != nil {
				return nil, err
			}
			if curInWin, err = money.Add(curInWin, m.pay); err != nil {
				return nil, err
			}
			if curPaidOn.IsZero() && curInWin >= target {
				curPaidOn = m.day
			}
		}

		// Band 2: [d + GraceDays + 1, opens(nextDue) - 1] — exclusively for d, late.
		for payIdx < len(moves) && moves[payIdx].day.Before(nextOpens) {
			m := moves[payIdx]
			payIdx++
			if m.pay <= 0 {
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
			if moves[zEnd].pay > 0 {
				hasZonePay = true
			}
			zEnd++
		}
		if hasZonePay {
			wantsPrev, err := p.wantsLate(d, curTotal, target, moves, suffixIn, &inIdx)
			if err != nil {
				return nil, err
			}
			for ; payIdx < zEnd; payIdx++ {
				m := moves[payIdx]
				if m.pay <= 0 {
					continue
				}
				var forPrev int64
				if wantsPrev {
					if target == 0 {
						if curTotal == 0 {
							forPrev = m.pay
						}
					} else if curTotal < target {
						forPrev = min(m.pay, target-curTotal)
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
					if nextPaidOn.IsZero() && nextInWin >= target {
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
// date. Nothing is missing when it is already met, marked as paid, unjudged because records start
// too late, or nothing was owed when its window opened.
func (p *Payments) wantsLate(due time.Time, given, target int64, moves []move, suffixIn []int64, inIdx *int) (bool, error) {
	if target == 0 && given > 0 {
		return false, nil
	}
	if target > 0 && given >= target {
		return false, nil
	}
	from := p.opens(due)
	hasKnownDue := !p.knownFrom.IsZero() && !due.Before(p.knownFrom)
	if given == 0 && !hasKnownDue && (p.first.IsZero() || !p.first.Before(from)) {
		return false, nil
	}
	for *inIdx < len(moves) && moves[*inIdx].day.Before(from) {
		*inIdx++
	}
	if p.known {
		owedThen, err := money.Add(p.owed, suffixIn[*inIdx])
		if err != nil {
			return false, err
		}
		if owedThen <= 0 {
			return false, nil
		}
	}
	if p.settled != nil {
		marked, err := p.settled(due)
		if err != nil || marked {
			return false, err
		}
	}
	return true, nil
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
	with, err := money.Sub(stated, passed)
	if err != nil {
		return Terms{}, payoff.Schedule{}, payoff.Summary{}, err
	}
	next, _ := Next(domain.Account{DueDayOfMonth: day}, first)
	out, plan, sum, err := of(account, with, includes, next, day, keepRows)
	out.Owed, out.Passed = now.Owed, passed
	if err == nil && keepRows && len(plan.Rows) > 0 {
		plan.Rows[0].InterestMinor += passed
		plan.Rows[0].PrincipalMinor -= passed
		plan.Interest, err = money.Add(plan.Interest, passed)
	}
	if err == nil && !keepRows && sum.Months > 0 {
		sum.Interest, err = money.Add(sum.Interest, passed)
	}
	return out, plan, sum, err
}

// Later returns the terms of a debt whose payment on first was made already: they begin a month later, and
// the interest of the month between is owed on top. The arguments are those of Of.
func Later(account domain.Account, stated, includes int64, first time.Time, day int) (Terms, error) {
	out, _, err := LaterSummary(account, stated, includes, first, day)
	return out, err
}
