// SPDX-License-Identifier: MIT

package kernelread

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Settled returns the question whether a due date of a bill is dealt with: somebody marked it as
// paid, a transaction was matched to it, or the app has booked it.
func Settled(r kernel.Reader) (bills.Settled, error) {
	raw, _, err := kernel.Value(r, kernel.Values, bills.PaidKey)
	if err != nil {
		return nil, err
	}
	paid, err := bills.Paid(raw)
	if err != nil {
		return nil, err
	}
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return nil, err
	}
	matched := map[string]bool{}
	for _, link := range links {
		if item, due, ok := link.OccurrenceRef(); ok {
			matched[billmatch.Key(item, due)] = true
		}
	}
	return func(billID string, due time.Time) (bool, error) {
		if _, ok := paid[domain.OccurrenceKey(billID, due)]; ok {
			return true, nil
		}
		item, repeats := bills.RecurringIDFromAccount(billID)
		if !repeats || matched[billmatch.Key(item, due)] {
			return repeats, nil
		}
		_, booked, err := kernel.Value(r, kernel.Values, bills.BookedKey(item, due))
		return booked, err
	}, nil
}
