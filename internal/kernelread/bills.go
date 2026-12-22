// SPDX-License-Identifier: MIT

package kernelread

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/cancelwatch"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Recurring returns the bills, subscriptions and income that repeat, with those marked that somebody
// cancelled. Whoever asks an item whether it is in use or when it is due reads it here, because the
// stored item does not know that it was cancelled.
func Recurring(r kernel.Reader) ([]domain.Recurring, error) {
	items, err := kernel.List(r, kernel.Recurring)
	if err != nil {
		return nil, err
	}
	cancelled, err := kernel.List(r, kernel.Cancellations)
	if err != nil {
		return nil, err
	}
	return cancelwatch.Mark(items, cancelled), nil
}

// DueDates knows which due dates of bills are dealt with.
type DueDates struct {
	r kernel.Reader
	// Marked has the due dates that somebody marked as paid, by domain.OccurrenceKey.
	Marked map[string]int64
	// Matched has the transaction that pays a due date, by billmatch.Key.
	Matched map[string]string
}

// ReadDueDates loads them.
func ReadDueDates(r kernel.Reader) (DueDates, error) {
	raw, _, err := kernel.Value(r, kernel.Values, bills.PaidKey)
	if err != nil {
		return DueDates{}, err
	}
	out := DueDates{r: r, Matched: map[string]string{}}
	if out.Marked, err = bills.Paid(raw); err != nil {
		return DueDates{}, err
	}
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return DueDates{}, err
	}
	for _, link := range links {
		if item, due, ok := link.OccurrenceRef(); ok {
			out.Matched[billmatch.Key(item, due)] = link.Primary()
		}
	}
	return out, nil
}

// Booked reports whether the app has booked a due date, also when the transactions are gone since.
func (d DueDates) Booked(itemID string, due time.Time) (bool, error) {
	_, booked, err := kernel.Value(d.r, kernel.Values, bills.BookedKey(itemID, due))
	return booked, err
}

// Settled reports whether nothing is left to do about a due date of a bill: somebody marked it as
// paid, a transaction was matched to it, or the app has booked it. It is a bills.Settled.
func (d DueDates) Settled(billID string, due time.Time) (bool, error) {
	if _, ok := d.Marked[domain.OccurrenceKey(billID, due)]; ok {
		return true, nil
	}
	item, repeats := bills.RecurringIDFromAccount(billID)
	if !repeats {
		return false, nil
	}
	if _, ok := d.Matched[billmatch.Key(item, due)]; ok {
		return true, nil
	}
	return d.Booked(item, due)
}

// longestCatchUp bounds how many due dates one item can move past at once.
const longestCatchUp = 600

// Next returns item with its next due date moved past those that are dealt with.
func (d DueDates) Next(item domain.Recurring) (domain.Recurring, error) {
	for range longestCatchUp {
		done, err := d.Settled(bills.RecurringBill(item.ID), item.NextDue)
		if err != nil || !done {
			return item, err
		}
		item = item.Advance()
	}
	return item, nil
}

// ByDay returns item with its next due date as a plain day. Older versions stored a time with it.
func ByDay(item domain.Recurring) domain.Recurring {
	if !item.NextDue.IsZero() {
		item.NextDue = dateutil.CalendarDayUTC(item.NextDue)
	}
	return item
}

// NamedDay returns the day that names a payment of a bill, when it is asked for the day on which the
// payment is due. The two differ when somebody put the payment on another day.
func NamedDay(r kernel.Reader, billID string, day time.Time) (time.Time, error) {
	id, repeats := bills.RecurringIDFromAccount(billID)
	if !repeats {
		return day, nil
	}
	item, _, err := kernel.Get(r, kernel.Recurring, id)
	return item.ScheduledOn(day), err
}

// Settled returns the question whether a due date of a bill is dealt with, as DueDates.Settled.
func Settled(r kernel.Reader) (bills.Settled, error) {
	known, err := ReadDueDates(r)
	if err != nil {
		return nil, err
	}
	return known.Settled, nil
}
