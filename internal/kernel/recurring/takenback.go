// SPDX-License-Identifier: MIT

package recurring

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// unbooked are the open due dates up to today of the items that book themselves.
type unbooked struct {
	count int
	// back has those whose booking somebody took back, by bills.BookedKey. The app does not book them
	// again by itself (#779).
	back map[string]bool
}

// readUnbooked finds them. A due date that was booked once and is open now was taken back: undoing takes
// away the mark that it was booked, while deleting the transaction leaves it. The history still says that
// the mark was set.
func readUnbooked(r kernel.Reader, items []domain.Recurring, settled bills.Settled, today time.Time) (unbooked, error) {
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return unbooked{}, err
	}
	var open []string
	for _, item := range items {
		if !booksItself(item) || txnclassify.PaysArchived(item, accounts) {
			continue
		}
		for _, p := range kernelread.ByDay(item).OpenPayments(time.Time{}, today) {
			done, err := settled(bills.RecurringBill(item.ID), p.Scheduled)
			if err != nil {
				return unbooked{}, err
			}
			if !done {
				open = append(open, bills.BookedKey(item.ID, p.Scheduled))
			}
		}
	}
	back, err := kernelread.WasSet(r, open...)
	return unbooked{count: len(open), back: back}, err
}

// booksItself reports whether the app books an item on its due dates.
func booksItself(item domain.Recurring) bool {
	return !item.Paused && item.Autopost && item.AccountID != "" && !item.NextDue.IsZero()
}

// takenBack reports whether somebody took the booking of an open due date back.
func (u unbooked) takenBack(itemID string, due time.Time) bool {
	return u.back[bills.BookedKey(itemID, due)]
}

// toPost counts what PostDue would book.
func (u unbooked) toPost() int { return u.count - len(u.back) }
