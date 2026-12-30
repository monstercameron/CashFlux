// SPDX-License-Identifier: MIT

package dues

import (
	"cmp"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
)

// Incomes lists the income that is open from today up to a day.
func (b Book) Incomes(to time.Time) ([]Due, error) {
	var out []Due
	until := b.arrivalsUntil()
	for _, item := range b.Items {
		if item.Paused || !item.Amount.IsPositive() {
			continue
		}
		for _, p := range item.Payments(b.Today, to) {
			if p.Scheduled.Before(item.NextDue) {
				continue
			}
			state, err := b.state(bills.Bill{}, item, p)
			if err != nil {
				return nil, err
			}
			if state != Open {
				continue
			}
			if !p.Day.After(until) {
				came, err := b.arrivals()
				if err != nil {
					return nil, err
				}
				if came[billmatch.Key(item.ID, p.Scheduled)] != "" {
					continue
				}
			}
			d, err := b.income(item, p, state)
			if err != nil {
				return nil, err
			}
			out = append(out, d)
		}
	}
	byDay(out)
	return out, nil
}

// entered lists the transactions that are entered for a day after today, up to a day.
func (b Book) entered(to time.Time) ([]Due, error) {
	n := 0
	for _, at := range b.future {
		t := &b.Transactions[at]
		if _, known := b.accounts[t.AccountID]; !known || t.Amount.IsZero() {
			continue
		}
		if !dateutil.CalendarDayUTC(t.Date).After(to) {
			n++
		}
	}
	if n == 0 {
		return nil, nil
	}
	out := make([]Due, 0, n)
	for _, at := range b.future {
		t := &b.Transactions[at]
		if _, known := b.accounts[t.AccountID]; !known || t.Amount.IsZero() {
			continue
		}
		day := dateutil.CalendarDayUTC(t.Date)
		if day.After(to) {
			continue
		}
		amount := t.Amount
		d, err := b.complete(Due{Name: cmp.Or(t.Payee, t.Desc), Day: day, State: Entered, Amount: amount, AccountID: t.AccountID})
		if err != nil {
			return nil, err
		}
		d.TransactionID, d.Paid, d.PaidOn = t.ID, &amount, day
		out = append(out, d)
	}
	return out, nil
}
