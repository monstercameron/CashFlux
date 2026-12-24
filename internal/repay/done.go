// SPDX-License-Identifier: MIT

package repay

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
)

// Done reports whether nothing is left to pay for a due date: somebody marked it as paid, or at least the
// payment saved for the debt came in for it, together or in parts. When none is saved, any payment will do.
// One that came after the days on which On counts it was late, and still pays the due date when it came
// before the next one. From today on it is done too when nothing is owed.
//
// Household.Done knows in addition what the app books by itself; everybody asks that one.
func (p *Payments) Done(due time.Time) (bool, error) {
	if p.settled != nil {
		if marked, err := p.settled(due); err != nil || marked {
			return marked, err
		}
	}
	if p.known && p.owed <= 0 && !due.Before(p.today) {
		return true, nil
	}
	paid, err := p.paidFor(due)
	return paid > 0 && paid >= least(p.account), err
}

// paidFor adds up what came in for a due date, also late.
func (p *Payments) paidFor(due time.Time) (int64, error) {
	from, before, paid := p.opens(due), p.next(due), int64(0)
	for _, m := range p.moves {
		if m.day.Before(from) || !m.day.Before(before) {
			continue
		}
		var err error
		if paid, err = money.Add(paid, max(0, m.pay)); err != nil {
			return 0, err
		}
	}
	return paid, nil
}

// next is the due date after another one.
func (p *Payments) next(due time.Time) time.Time {
	return bills.NextDue(dayOf(p.account), due.AddDate(0, 0, 1))
}

// PaidOn returns the day on which the payments for a due date came to the one saved for the debt. It is
// zero when they did not on the days on which On counts them, also when somebody marked it as paid.
func (p *Payments) PaidOn(due time.Time) (time.Time, error) {
	window, err := p.On(due)
	if err != nil {
		return time.Time{}, err
	}
	moves := slices.Clone(p.moves)
	slices.SortStableFunc(moves, func(a, b move) int { return a.day.Compare(b.day) })
	paid := int64(0)
	for _, m := range moves {
		if m.pay <= 0 || m.day.Before(window.From) || m.day.After(window.To) {
			continue
		}
		if paid, err = money.Add(paid, m.pay); err != nil {
			return time.Time{}, err
		}
		if paid >= least(p.account) {
			return m.day, nil
		}
	}
	return time.Time{}, nil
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
