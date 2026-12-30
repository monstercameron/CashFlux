// SPDX-License-Identifier: MIT

package kernelread

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// absMoney returns the magnitude of m, clamping math.MinInt64 so damaged records never panic.
func absMoney(m money.Money) money.Money {
	out, err := m.AbsChecked()
	if err != nil {
		return money.New(math.MaxInt64, m.Currency)
	}
	return out
}

// later is the payment of a due date that is entered for a day after today.
type later struct {
	itemID string
	due    time.Time
	t      domain.Transaction
}

// enteredLater returns the payments that are entered for a day after today, also those that somebody booked on
// Bills with such a day, by day. The due dates that they pay are settled, but the money is still there.
func (d *Debts) enteredLater() []later {
	ahead := map[string]domain.Transaction{}
	for _, t := range d.transactions {
		if t.Amount.IsNegative() && dateutil.CalendarDayUTC(t.Date).After(d.Today) {
			ahead[t.ID] = t
		}
	}
	if len(ahead) == 0 {
		return nil
	}
	var out []later
	counted := map[string]bool{} // two old matches of one due date or of one payment are one payment
	for _, link := range d.links {
		itemID, due, ok := link.OccurrenceRef()
		key := billmatch.Key(itemID, due)
		if !ok || counted[key] || d.dueDates.Matched[key] != link.Primary() {
			continue
		}
		counted[key] = true
		if t, there := ahead[link.Primary()]; there {
			out = append(out, later{itemID, dateutil.CalendarDayUTC(due), t})
		}
	}
	for key, at := range d.dueDates.Marked {
		if at <= d.Now.Unix() {
			continue
		}
		cut := strings.LastIndex(key, "|")
		itemID, repeats := bills.RecurringIDFromAccount(key[:max(cut, 0)])
		due, err := time.Parse(dateutil.Layout, key[cut+1:])
		if !repeats || err != nil || counted[billmatch.Key(itemID, due)] {
			continue
		}
		for _, side := range []string{"transaction", "out"} {
			if t, there := ahead[transfer.RowID(bills.BookingID(itemID, due), side)]; there {
				out = append(out, later{itemID, due, t})
			}
		}
	}
	slices.SortFunc(out, func(a, b later) int { return cmp.Or(a.t.Date.Compare(b.t.Date), cmp.Compare(a.t.ID, b.t.ID)) })
	return out
}

// Entered returns the bills whose payment is entered for a day after today, from an account that holds cash.
// Nobody has to act on them, so they are Settled, but the money is still there and is not free. Each one is due
// on the day of its payment, and its Scheduled is the due date that is paid.
func (d *Debts) Entered() []bills.Bill {
	ahead := d.enteredLater()
	if len(ahead) == 0 {
		return nil
	}
	cash := map[string]bool{}
	for _, account := range d.InUse {
		cash[account.ID] = accountkind.Counts(account) && accountkind.Of(account, d.Today) == accountkind.Cash
	}
	names := make(map[string]string, len(d.items))
	for _, item := range d.items {
		names[item.ID] = item.Label
	}
	var out []bills.Bill
	for _, l := range ahead {
		name, known := names[l.itemID]
		if !known || !cash[l.t.AccountID] {
			continue
		}
		day := dateutil.CalendarDayUTC(l.t.Date)
		out = append(out, bills.Bill{AccountID: bills.RecurringBill(l.itemID), Name: name, Amount: absMoney(l.t.Amount), DueDate: day,
			Scheduled: l.due, DaysUntil: dateutil.DaysBetween(d.Today, day)})
	}
	return bills.Sorted(out)
}
