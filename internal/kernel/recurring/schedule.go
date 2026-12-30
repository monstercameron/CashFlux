// SPDX-License-Identifier: MIT

package recurring

import (
	"time"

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

// requireLive returns an item by ID, treating soft-removed items as not found.
func requireLive(r kernel.Reader, id string) (domain.Recurring, error) {
	item, err := kernel.Require(r, kernel.Recurring, id)
	if err != nil {
		return item, err
	}
	if !item.RemovedOn.IsZero() {
		return domain.Recurring{}, kernel.ErrNotFound
	}
	return item, nil
}

// scheduled returns an item with its next due date as a plain day, and marked when it was cancelled.
func scheduled(r kernel.Reader, id string) (domain.Recurring, error) {
	item, err := requireLive(r, id)
	if err != nil {
		return item, err
	}
	cancelled, err := kernel.List(r, kernel.Cancellations)
	if err != nil {
		return item, err
	}
	return kernelread.ByDay(cancelwatch.Mark([]domain.Recurring{item}, cancelled)[0]), nil
}

// marked reports whether a due date is on the list of those that are paid or skipped. What the app books is on
// it too.
func (d dates) marked(itemID string, due time.Time) bool {
	_, ok := d.Marked[domain.OccurrenceKey(bills.RecurringBill(itemID), due)]
	return ok
}
