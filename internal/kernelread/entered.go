// SPDX-License-Identifier: MIT

package kernelread

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// Entered returns the bills whose payment is entered for a day after today, from an account that holds cash.
// Nobody has to act on them, so they are Settled, but the money is still there and is not free. Each one is due
// on the day of its payment, and its Scheduled is the due date that is paid.
func (d *Debts) Entered() []bills.Bill {
	cash := map[string]bool{}
	for _, account := range d.InUse {
		cash[account.ID] = accountkind.Counts(account) && accountkind.Of(account, d.Today) == accountkind.Cash
	}
	later := map[string]domain.Transaction{}
	for _, t := range d.transactions {
		if cash[t.AccountID] && t.Amount.IsNegative() && dateutil.CalendarDayUTC(t.Date).After(d.Today) {
			later[t.ID] = t
		}
	}
	if len(later) == 0 {
		return nil
	}
	names := make(map[string]string, len(d.items))
	for _, item := range d.items {
		names[item.ID] = item.Label
	}
	var out []bills.Bill
	for _, link := range d.links {
		itemID, due, ok := link.OccurrenceRef()
		t, there := later[link.Primary()]
		name, known := names[itemID]
		if !ok || !there || !known {
			continue
		}
		day := dateutil.CalendarDayUTC(t.Date)
		out = append(out, bills.Bill{AccountID: bills.RecurringBill(itemID), Name: name, Amount: t.Amount.Abs(), DueDate: day,
			Scheduled: dateutil.CalendarDayUTC(due), DaysUntil: dateutil.DaysBetween(d.Today, day)})
	}
	return bills.Sorted(out)
}

// paidLater reports whether the payment of a settled due date is entered for a day after today.
func (d DueDates) paidLater(billID string, due, now time.Time) (bool, error) {
	on, err := d.SettledOn(billID, due, now)
	return on.After(dateutil.CalendarDayUTC(now)), err
}
