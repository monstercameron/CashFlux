// SPDX-License-Identifier: MIT

package repay

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// loanBill is a due date of a bill of a loan, with what it lacks.
type loanBill struct {
	ask
	cardBill
}

// payLoan says which of its bills the payments on a loan are for that has several, and no payment day of its own. A payment
// that the app booked is for its due date. Any other is for what somebody marked as paid on its day, or else for what is open:
// for the bill that asks for just as much, and then for the oldest one.
func (h Household) payLoan(p *Payments, paying []domain.Recurring, list map[string]*inflow) error {
	var pieces []piece
	for id, x := range list {
		pieces = append(pieces, piece{move: move{id: id, day: x.day, pay: x.came}, own: x.came})
	}
	if len(pieces) == 0 {
		return nil
	}
	slices.SortFunc(pieces, func(a, b piece) int { // the largest of a day first, as in allocate
		return cmp.Or(a.day.Compare(b.day), cmp.Compare(b.own, a.own), cmp.Compare(a.id, b.id))
	})
	due, err := h.loanBills(paying, pieces[0].day, pieces[len(pieces)-1].day)
	if err != nil {
		return err
	}
	booked := func(b *loanBill, x piece) bool {
		name, ok := p.names[x.id]
		return ok && name.bill == b.bill && name.named.Equal(b.named)
	}
	for i := range pieces {
		for _, choice := range []struct {
			has   func(*loanBill, piece) bool
			exact bool
		}{{booked, false}, {(*loanBill).markedWith, true}, {(*loanBill).markedWith, false}, {(*loanBill).awaits, true}, {(*loanBill).awaits, false}} {
			for k := range due {
				if !choice.has(&due[k], pieces[i]) {
					continue
				}
				value, err := p.worth(pieces[i], due[k].lacks.Currency)
				if err == nil && (!choice.exact || value.known && value.amount == due[k].lacks.Amount) {
					err = p.fill(&due[k].cardBill, pieces[i:i+1], list)
				}
				if err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// markedWith reports whether somebody marked a due date as paid on the day of a payment.
func (b *loanBill) markedWith(x piece) bool { return b.marked && b.on.Equal(x.day) }

// awaits reports whether a payment of a day can be for a due date that nobody marked as paid on that day: for one of the next
// month at most, and for one that is dealt with only close to that.
func (b *loanBill) awaits(x piece) bool {
	if b.marked && !b.skipped {
		return !x.day.After(later(b.day, b.on).AddDate(0, 0, GraceDays))
	}
	return !b.passedOver(x.day) && !b.day.After(dateutil.AddMonths(x.day, 1))
}

// loanBills are the due dates of bills that payments of some days can be for, by day.
func (h Household) loanBills(paying []domain.Recurring, first, last time.Time) (out []loanBill, err error) {
	from := dateutil.MonthStart(first)
	for _, item := range paying {
		if at := dateutil.MonthStart(item.NextDue); at.Before(from) {
			from = at
		}
	}
	from = dateutil.AddMonths(from, -longBehind)
	for month := from; !month.After(dateutil.AddMonths(last, 1)); month = dateutil.AddMonths(month, 1) {
		for _, item := range paying {
			asks, err := h.asksOf(item, month)
			if err != nil {
				return nil, err
			}
			for _, a := range asks {
				out = append(out, loanBill{a, cardBill{item: item.ID, lacks: a.amount}})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b loanBill) int { return cmp.Or(a.day.Compare(b.day), cmp.Compare(a.item, b.item)) })
	return out, nil
}
