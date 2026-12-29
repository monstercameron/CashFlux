// SPDX-License-Identifier: MIT

package repay

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// OnTheirDays returns what each of the open bills of a debt asks for when its day comes, once transfers of days to come
// are booked. It lets the days pass: each bill is asked with the rule for real payments (Payments.allocate) on its own
// day, and paid then as somebody pays it on Bills, before the next one is looked at. So whatever a transfer does to the
// bills in the end is what is expected of it.
//
// account is the debt as it is saved, without what WithBills adds. open are its bills by day, each with all that it asks
// for whatever was paid, and added the entries of the transfers in the books of the debt. A transfer of the day of a bill
// is there before the bill is paid.
func (h Household) OnTheirDays(account domain.Account, open []bills.Bill, added []domain.Transaction) ([]money.Money, error) {
	rows, out := slices.Concat(h.Rows(account.ID), added), make([]money.Money, len(open))
	for i, bill := range open {
		way, err := h.planned(bill)
		if err != nil {
			return nil, err
		}
		then := h.on(later(way.day, dateutil.CalendarDayUTC(h.Today)), account, rows)
		out[i] = money.Zero(bill.Amount.Currency)
		if done, err := then.Settled(bill.AccountID, bill.Named()); err != nil {
			return nil, err
		} else if done {
			continue
		}
		if out[i], err = then.Rest(bill); err != nil {
			return nil, err
		}
		pays, known, err := then.in(out[i], account.Currency)
		if err != nil {
			return nil, err
		}
		if !known || !pays.IsPositive() {
			continue // nobody knows how much of the debt it pays
		}
		_, way.itself = bills.RecurringIDFromAccount(bill.AccountID) // the payment of a bill names its due date, whoever books it
		if rows, _, err = then.paying(account, rows, way, pays.Amount, i); err != nil {
			return nil, err
		}
		h = h.after(way).goneOn(way)
	}
	return out, nil
}

// on is the household on a day to come, when these are the entries of one of its debts.
func (h Household) on(day time.Time, account domain.Account, rows []domain.Transaction) Household {
	out, today := h, dateutil.CalendarDayUTC(h.Today)
	out.Today, out.Now = day, h.now().AddDate(0, 0, dateutil.DaysBetween(today, day))
	out.Accounts = slices.Clone(h.Accounts)
	for i := range out.Accounts {
		if out.Accounts[i].ID == account.ID {
			out.Accounts[i] = account
		}
	}
	out.Accounts, out.Lent = WithBills(out.Accounts, h.Items, h.Rates)
	out.Rows = func(id string) []domain.Transaction {
		if id == account.ID {
			return rows
		}
		return h.Rows(id)
	}
	out.Stated = func(a domain.Account) (int64, bool) {
		if _, known := h.Stated(a); !known || a.ID != account.ID {
			return h.Stated(a)
		}
		stored, err := ledger.BalanceThrough(account, rows, day)
		return reconcile.Stated(stored.Amount, reconcile.ConventionFor(account)), err == nil
	}
	return out.Remembering()
}

// goneOn is the household once a bill that was paid is saved with its next due date.
func (h Household) goneOn(way planned) Household {
	id, repeats := bills.RecurringIDFromAccount(way.bill.AccountID)
	at := slices.IndexFunc(h.Items, func(item domain.Recurring) bool { return repeats && item.ID == id })
	if at < 0 || !dateutil.CalendarDayUTC(h.Items[at].NextDue).Equal(dateutil.CalendarDayUTC(way.bill.Named())) {
		return h // something earlier is still open
	}
	item := h.Items[at].Advance()
	for n := 0; n < maxPassed && !item.Ended(item.NextDue); n++ {
		if done, err := h.Dealt(way.bill.AccountID, item.NextDue); err != nil || !done {
			break
		}
		item = item.Advance()
	}
	h.Items = slices.Clone(h.Items)
	h.Items[at] = item
	return h.Remembering()
}
