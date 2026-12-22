// SPDX-License-Identifier: MIT

package recurring

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/cancelwatch"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// maxDates bounds how many due dates one item can catch up on at once.
const maxDates = 600

// dates knows which due dates are dealt with.
type dates struct{ kernelread.DueDates }

func readDates(r kernel.Reader) (dates, error) {
	known, err := kernelread.ReadDueDates(r)
	return dates{known}, err
}

// dealtWith reports whether nothing is left to do about a due date.
func (d dates) dealtWith(itemID string, due time.Time) (bool, error) {
	return d.Settled(bills.RecurringBill(itemID), due)
}

// scheduled returns an item with its next due date as a plain day, and marked when it was cancelled.
func scheduled(r kernel.Reader, id string) (domain.Recurring, error) {
	item, err := kernel.Require(r, kernel.Recurring, id)
	if err != nil {
		return item, err
	}
	cancelled, err := kernel.List(r, kernel.Cancellations)
	if err != nil {
		return item, err
	}
	return kernelread.ByDay(cancelwatch.Mark([]domain.Recurring{item}, cancelled)[0]), nil
}

// onlyMarked reports whether a due date is dealt with because somebody said so, and for no other reason.
func (d dates) onlyMarked(itemID string, due time.Time) (bool, error) {
	_, marked := d.Marked[domain.OccurrenceKey(bills.RecurringBill(itemID), due)]
	_, matched := d.Matched[billmatch.Key(itemID, due)]
	if !marked || matched {
		return false, nil
	}
	booked, err := d.Booked(itemID, due)
	return !booked, err
}
