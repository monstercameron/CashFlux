// SPDX-License-Identifier: MIT

package repay

import (
	"slices"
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
// was not paid is part of the next bill. A debt with items that stand for its payment is left out,
// because bills.Outstanding knows when an item is behind.
func (h Household) Behind(accounts []domain.Account) ([]bills.Bill, error) {
	list, err := h.behind(accounts)
	if err != nil {
		return nil, err
	}
	var out []bills.Bill
	for _, bill := range list {
		account, _ := domain.AccountByID(accounts, bill.AccountID)
		if bill.Amount, err = h.atMost(account, bill, bill.Amount); err != nil {
			return nil, err
		}
		if bill.Amount.Amount > 0 {
			out = append(out, bill)
		}
	}
	return out, nil
}

// behind is Behind without what is owed on the debt.
func (h Household) behind(accounts []domain.Account) ([]bills.Bill, error) {
	today := dateutil.CalendarDayUTC(h.Today)
	var out []bills.Bill
	for _, account := range accounts {
		if !hasBill(account) || bills.NextDue(account.DueDayOfMonth, today).Equal(today) {
			continue
		}
		due := previous(account.DueDayOfMonth, today)
		if _, ok := h.ItemIn(account, due); ok || h.payers().In(due).Covered(account.ID) {
			continue
		}
		payments, err := h.Payments(account)
		if err != nil {
			return nil, err
		}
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
// too late, what is owed was confirmed since, nothing was owed or is owed now, or no payment of this debt was ever entered, so that its
// payments are likely made without telling the app. Not late is one that may still be booked, and one of
// which a part came in.
func (p *Payments) open(due time.Time) (rest int64, part, waiting bool, err error) {
	if p.known && p.owed <= 0 {
		return 0, false, false, nil
	}
	m, err := p.month(due)
	if err != nil {
		return 0, false, false, err
	}
	paid, err := p.given(due)
	if err != nil {
		return 0, false, false, err
	}
	k := max(0, m.find(p.account.ID, p.account.ID, due))
	if m.asks[k].marked || m.asks[k].over || p.pays(due, paid.part(k), m.asks[k].amount) {
		return 0, false, false, nil
	}
	found, err := p.On(due)
	if err != nil || found.Verdict == Unjudged || found.Verdict == Unsure {
		return 0, false, false, err
	}
	if slices.ContainsFunc(p.moves, func(m move) bool { return m.unsure != nil && m.day.After(found.To) }) {
		return 0, false, false, nil
	}
	if ever, err := p.ever(due); err != nil || !ever {
		return 0, false, false, err
	}
	part = paid.part(k).own > 0
	rest = m.asks[k].amount.Amount - paid.part(k).in(m.asks[k].amount.Currency)
	return rest, part, part || !found.To.Before(p.today), nil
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
		if m, err := p.month(due); err != nil || slices.ContainsFunc(m.asks, func(a ask) bool { return a.marked }) {
			return err == nil, err
		}
		due = previous(p.account.DueDayOfMonth, due)
	}
	return false, nil
}
