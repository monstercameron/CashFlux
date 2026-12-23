// SPDX-License-Identifier: MIT

package repay

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Done reports whether nothing is left to pay for a due date: somebody marked it as paid, or at least the
// payment saved for the debt came in on the days that count for it, together or in parts. When none is
// saved, any payment will do. From today on it is done too when nothing is owed.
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
	found, err := p.On(due)
	return found.Amount > 0 && found.Amount >= least(p.account), err
}

// PaidOn returns the day on which the payments for a due date came to the one saved for the debt. It is
// zero when they did not, also when somebody marked it as paid.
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

// Later returns the terms of a debt whose payment on first was made already: they begin a month later, and
// the interest of the month between is owed on top. The arguments are those of Of.
func Later(account domain.Account, stated, includes int64, first time.Time, day int) (Terms, error) {
	now, err := Of(account, stated, includes, first, day)
	if err != nil || now.Owed == 0 {
		return now, err
	}
	passed, err := Interest(now.Owed, now.APR, 1)
	if err != nil {
		return Terms{}, err
	}
	with, err := money.Sub(stated, passed)
	if err != nil {
		return Terms{}, err
	}
	next, _ := Next(domain.Account{DueDayOfMonth: day}, first)
	out, err := Of(account, with, includes, next, day)
	out.Owed, out.Passed = now.Owed, passed
	return out, err
}
