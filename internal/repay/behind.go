// SPDX-License-Identifier: MIT

package repay

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// yearOfPayments is how many due dates are looked at for one that somebody marked as paid.
const yearOfPayments = 12

// Behind returns the last payment of each debt that was due before today and is open, with what is left of
// it (#765). It is a bills.Behind. Only the last one is asked for, until the next payment day comes: what
// was not paid is part of the next bill. A debt with an item that stands for its payment is left out,
// because bills.Outstanding knows when an item is behind.
func (h Household) Behind(accounts []domain.Account) ([]bills.Bill, error) {
	today := dateutil.CalendarDayUTC(h.Today)
	var out []bills.Bill
	for _, account := range accounts {
		if !hasBill(account) || bills.NextDue(account.DueDayOfMonth, today).Equal(today) {
			continue
		}
		if _, ok := h.Item(account); ok {
			continue
		}
		payments, err := h.Payments(account)
		if err != nil {
			return nil, err
		}
		due := previous(account.DueDayOfMonth, today)
		rest, part, waiting, err := payments.open(due)
		if err != nil {
			return nil, err
		}
		if rest > 0 {
			out = append(out, bills.Bill{AccountID: account.ID, Name: account.Name, Amount: money.New(rest, account.MinPayment.Currency),
				DueDate: due, DaysUntil: -dateutil.DaysBetween(due, today), Waiting: waiting, Part: part})
		}
	}
	return out, nil
}

// open returns what is left to pay for a due date that has passed, whether a part of it came in, and
// whether it is not late. It is nothing when the records do not say that a payment is missing: money came in that may be it, they begin
// too late, nothing was owed or is owed now, or no payment of this debt was ever entered, so that its
// payments are likely made without telling the app. Not late is one that may still be booked, and one of
// which a part came in.
//
// A payment after the days that count for the due date still pays it, because it is no longer missing.
func (p *Payments) open(due time.Time) (rest int64, part, waiting bool, err error) {
	if p.known && p.owed <= 0 {
		return 0, false, false, nil
	}
	if done, err := p.Done(due); err != nil || done {
		return 0, false, false, err
	}
	found, err := p.On(due)
	if err != nil || found.Verdict == Unjudged || found.Verdict == Unsure {
		return 0, false, false, err
	}
	paid := found.Amount
	for _, m := range p.moves {
		if !m.day.After(found.To) {
			continue
		}
		if m.unsure != nil {
			return 0, false, false, nil
		}
		if paid, err = money.Add(paid, max(0, m.pay)); err != nil {
			return 0, false, false, err
		}
	}
	if paid >= least(p.account) {
		return 0, false, false, nil
	}
	if ever, err := p.ever(due); err != nil || !ever {
		return 0, false, false, err
	}
	rest = least(p.account) - paid
	if p.known {
		all, err := ending(p.account, p.owed)
		if err != nil {
			return 0, false, false, err
		}
		rest = min(rest, all)
	}
	return rest, paid > 0, paid > 0 || found.Verdict == Waiting, nil
}

// ever reports whether the app has heard of any payment of the debt: one was entered, or somebody marked a
// due date up to due as paid.
func (p *Payments) ever(due time.Time) (bool, error) {
	for _, m := range p.moves {
		if m.pay > 0 {
			return true, nil
		}
	}
	for range yearOfPayments {
		if p.settled == nil {
			break
		}
		if marked, err := p.settled(due); err != nil || marked {
			return marked, err
		}
		due = previous(p.account.DueDayOfMonth, due)
	}
	return false, nil
}
