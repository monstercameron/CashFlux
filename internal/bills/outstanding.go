// SPDX-License-Identifier: MIT

package bills

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// Settled reports whether nothing is left to do about one due date of a bill. The bill is
// "recurring:" and the id of an item, or the id of an account with a minimum payment.
type Settled func(billID string, due time.Time) (bool, error)

// Rest returns what is still to be paid of a bill that is open, when a part of it was paid already.
type Rest func(bill Bill) (money.Money, error)

// Behind returns the payments of debts that were due before today and are open, one at most for each of the
// accounts and with what is still to be paid. Outstanding cannot tell them from those that a larger
// payment covered, because that takes the entries of the debt.
type Behind func(accounts []domain.Account) ([]Bill, error)

// WithBehind adds to bills what behind returns for accounts, soonest first. Without behind they stay as
// they are.
func WithBehind(list []Bill, accounts []domain.Account, behind Behind) ([]Bill, error) {
	if behind == nil {
		return list, nil
	}
	more, err := behind(accounts)
	if err != nil {
		return nil, err
	}
	return Sorted(list, more), nil
}

// Sorted returns several lists of bills as one, soonest first.
func Sorted(lists ...[]Bill) []Bill {
	out := slices.Concat(lists...)
	slices.SortStableFunc(out, func(a, b Bill) int {
		switch {
		case billLess(a, b):
			return -1
		case billLess(b, a):
			return 1
		}
		return 0
	})
	return out
}

// Left returns bills with what is still to be paid of each. Without rest they stay as they are.
func Left(list []Bill, rest Rest) ([]Bill, error) {
	if rest == nil {
		return list, nil
	}
	out := slices.Clone(list)
	for i, bill := range out {
		var err error
		if out[i].Amount, err = rest(bill); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// maxOverdue bounds how many missed due dates of one item are looked at.
const maxOverdue = 600

// Outstanding returns the payments nobody has dealt with, up to and including until, soonest first.
//
// An item that is behind is listed once for the past, on its first open due date, however many it
// missed: most people who are behind have paid and not said so, and counting every missed date
// would turn a forgotten item into a large debt. A bill the biller collects is never behind,
// because nobody has to act. The payment of a debt without an item is not in it either: see Behind. What was due
// before an item was cancelled is still open.
func Outstanding(accounts []domain.Account, recurring []domain.Recurring, settled Settled, today, until time.Time, rates currency.Rates) ([]Bill, error) {
	payers := PayersOf(accounts, recurring, rates)
	var late []Bill
	yesterday := dateOnly(today).AddDate(0, 0, -1)
	for _, item := range recurring {
		if txnclassify.PaysArchived(item, accounts) {
			continue
		}
		anchor := ""
		if debt, ok := payers.Debt(item.ID); ok {
			if standIn, ok := payers.StandIn(debt.ID); ok && standIn.ID == item.ID && asks(debt) {
				anchor = debt.ID
			}
		}
		bill, behind, err := overdue(item, anchor, settled, today, yesterday)
		if err != nil {
			return nil, err
		}
		if behind {
			late = append(late, bill)
		}
	}
	out := attachDebt(accounts, recurring, payers, late)
	for _, bill := range OccurrencesWithin(accounts, recurring, today, until, rates) {
		named := bill.Named()
		done, err := settled(bill.AccountID, named)
		if err != nil {
			return nil, err
		}
		if !done && bill.AnchorAccountID != "" && bill.AnchorAccountID != bill.AccountID {
			done, err = settled(bill.AnchorAccountID, named)
			if err != nil {
				return nil, err
			}
		}
		if !done {
			out = append(out, bill)
		}
	}
	return Sorted(out), nil
}

// attachDebt runs Payers.Merge and DedupeObligations on overdue recurring bills against matching
// liability statements on the same scheduled dates, so an overdue bill of a debt keeps its
// TransferAccountID, TransferAccountName, and AnchorAccountID.
func attachDebt(accounts []domain.Account, recurring []domain.Recurring, payers Payers, late []Bill) []Bill {
	if len(late) == 0 {
		return nil
	}
	seen := map[time.Time]bool{}
	var dates []time.Time
	for _, bill := range late {
		day := bill.Named()
		if !seen[day] {
			seen[day] = true
			dates = append(dates, day)
		}
	}
	combined := make([]Bill, 0, len(late))
	for _, a := range accounts {
		if a.Archived || a.Class != domain.ClassLiability || !asks(a) {
			continue
		}
		var orig time.Time
		if !a.OriginationDate.IsZero() {
			orig = dateutil.CalendarDayUTC(a.OriginationDate)
		}
		for _, day := range dates {
			if !orig.IsZero() && day.Before(orig) {
				continue
			}
			if NextDue(a.DueDayOfMonth, dateutil.MonthStart(day)).Equal(day) {
				combined = append(combined, Bill{
					AccountID: a.ID,
					Name:      a.Name,
					Amount:    a.PaymentOn(day).Abs(),
					DueDate:   day,
				})
			}
		}
	}
	combined = append(combined, late...)
	combined = Sorted(combined)
	combined = DedupeObligations(payers.Merge(combined), recurring)
	return slices.DeleteFunc(combined, func(bill Bill) bool {
		_, isRecurring := RecurringIDFromAccount(bill.AccountID)
		return !isRecurring
	})
}

// overdue returns the first open due date of an item before today, and how many follow it.
func overdue(item domain.Recurring, anchor string, settled Settled, today, yesterday time.Time) (Bill, bool, error) {
	if item.Paused || item.Autopay || !item.Amount.IsNegative() || item.ID == "" || item.Label == "" || item.NextDue.IsZero() {
		return Bill{}, false, nil
	}
	billID := RecurringBill(item.ID)
	first, open := Bill{}, 0
	for i, p := range byDay(item).OpenPayments(time.Time{}, yesterday) {
		if i == maxOverdue {
			break
		}
		done, err := settled(billID, p.Scheduled)
		if err != nil {
			return Bill{}, false, err
		}
		if !done && anchor != "" && anchor != billID {
			done, err = settled(anchor, p.Scheduled)
			if err != nil {
				return Bill{}, false, err
			}
		}
		if !done {
			if open++; open == 1 {
				first = ofItem(item, p, today)
			}
		}
	}
	first.Missed = max(open-1, 0)
	return first, open > 0, nil
}
