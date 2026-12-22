// SPDX-License-Identifier: MIT

package bills

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// Settled reports whether nothing is left to do about one due date of a bill. The bill is
// "recurring:" and the id of an item, or the id of an account with a minimum payment.
type Settled func(billID string, due time.Time) (bool, error)

// maxOverdue bounds how many missed due dates of one item are looked at.
const maxOverdue = 600

// Outstanding returns the payments nobody has dealt with, up to and including until, soonest first.
//
// An item that is behind is listed once for the past, on its first open due date, however many it
// missed: most people who are behind have paid and not said so, and counting every missed date
// would turn a forgotten item into a large debt. A bill the biller collects is never behind,
// because nobody has to act. A minimum payment is not either: the app cannot tell a missed one from
// one that was part of a larger payment. What was due before an item was cancelled is still open.
func Outstanding(accounts []domain.Account, recurring []domain.Recurring, transactions []domain.Transaction, settled Settled, today, until time.Time) ([]Bill, error) {
	var out []Bill
	for _, item := range recurring {
		bill, behind, err := overdue(item, settled, today)
		if err != nil {
			return nil, err
		}
		if behind {
			out = append(out, bill)
		}
	}
	coming := FilterPaid(OccurrencesWithin(accounts, recurring, today, until), nil, transactions)
	for _, bill := range coming {
		done := false
		for _, id := range bill.Identities() {
			paid, err := settled(id, bill.DueDate)
			if err != nil {
				return nil, err
			}
			done = done || paid
		}
		if !done {
			out = append(out, bill)
		}
	}
	slices.SortStableFunc(out, func(a, b Bill) int {
		switch {
		case billLess(a, b):
			return -1
		case billLess(b, a):
			return 1
		}
		return 0
	})
	return out, nil
}

// overdue returns the first open due date of an item before today, and how many follow it.
func overdue(item domain.Recurring, settled Settled, today time.Time) (Bill, bool, error) {
	if item.Paused || item.Autopay || !item.Amount.IsNegative() || item.ID == "" || item.Label == "" || item.NextDue.IsZero() {
		return Bill{}, false, nil
	}
	first, open := Bill{}, 0
	due := dateOnly(item.NextDue)
	for i := 0; i < maxOverdue && due.Before(dateOnly(today)) && !item.Ended(due); i++ {
		done, err := settled(RecurringBill(item.ID), due)
		if err != nil {
			return Bill{}, false, err
		}
		if !done {
			if open++; open == 1 {
				first = Bill{AccountID: RecurringBill(item.ID), Name: item.Label, Amount: item.Amount.Abs(),
					DueDate: due, DaysUntil: daysBetween(today, due)}
			}
		}
		next := dateOnly(item.DueAfter(due))
		if !next.After(due) {
			break
		}
		due = next
	}
	first.Missed = max(open-1, 0)
	return first, open > 0, nil
}
