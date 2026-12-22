// SPDX-License-Identifier: MIT

package recurring

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// maxDates bounds how many due dates one item can catch up on at once.
const maxDates = 600

// dates knows which due dates are dealt with.
type dates struct {
	r       kernel.Reader
	marked  map[string]int64
	matched map[string]string // occurrence -> transaction
}

func readDates(r kernel.Reader) (dates, error) {
	raw, _, err := kernel.Value(r, kernel.Values, bills.PaidKey)
	if err != nil {
		return dates{}, err
	}
	out := dates{r: r, matched: map[string]string{}}
	if out.marked, err = bills.Paid(raw); err != nil {
		return dates{}, err
	}
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return dates{}, err
	}
	for _, link := range links {
		if item, due, ok := link.OccurrenceRef(); ok {
			out.matched[billmatch.Key(item, due)] = link.Primary()
		}
	}
	return out, nil
}

// booked reports whether the app has booked a due date, also when the transactions are gone since.
func (d dates) booked(itemID string, due time.Time) (bool, error) {
	_, booked, err := kernel.Value(d.r, kernel.Values, bills.BookedKey(itemID, due))
	return booked, err
}

// dealtWith reports whether nothing is left to do about a due date.
func (d dates) dealtWith(itemID string, due time.Time) (bool, error) {
	if _, ok := d.marked[domain.OccurrenceKey(bills.RecurringBill(itemID), due)]; ok {
		return true, nil
	}
	if _, ok := d.matched[billmatch.Key(itemID, due)]; ok {
		return true, nil
	}
	return d.booked(itemID, due)
}

// open returns item with its next due date moved past those that are dealt with.
func (d dates) open(item domain.Recurring) (domain.Recurring, error) {
	for range maxDates {
		done, err := d.dealtWith(item.ID, item.NextDue)
		if err != nil || !done {
			return item, err
		}
		item = item.Advance()
	}
	return item, nil
}

// byDay returns item with its next due date as a plain day. Older versions stored a time with it.
func byDay(item domain.Recurring) domain.Recurring {
	if !item.NextDue.IsZero() {
		item.NextDue = dateutil.CalendarDayUTC(item.NextDue)
	}
	return item
}
