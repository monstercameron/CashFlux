// SPDX-License-Identifier: MIT

package repay

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// secondSuffix follows the month in the id of a second entry for taxes and insurance in it. Two regular payments
// can fall in one month, such as those of April 3 on March 30 and of March 3 on that day, and each contains
// them. A third one, as when the one of February was late, has a number after it. The first one keeps the id that
// it always had. Interest needs no second entry: it is charged for the months since the payment before.
const secondSuffix = "-next"

// secondKey is what follows the loan in the id of the second entry of a month, or of a later one.
func secondKey(month string, n int) string {
	if n <= 1 {
		return month + secondSuffix
	}
	return month + secondSuffix + "-" + strconv.Itoa(n)
}

// monthOfKey is the month of an entry, without the mark of a second one.
func monthOfKey(key string) string {
	month, _, _ := strings.Cut(key, secondSuffix)
	return month
}

// seconds returns the payments that need a second entry in their month, by secondKey.
//
// Every payment that contains taxes and insurance is for a due date, in the order in which they were made: for
// the one before the payment when that is still open, else for the one in whose days it falls (Payments.opens).
// The first payment of a month always has an entry. The next ones need one when they are for a due date that
// nothing was paid for, unless the first payment of a later month turns out to be for that one: the payment
// in between was something extra then. One that is for a due date with the lender's own charge needs none.
func (b *Book) seconds() map[string]domain.Transaction {
	if b.Account.DueDayOfMonth <= 0 || b.Account.PaymentIncludes == nil {
		return nil
	}
	months := map[string][]domain.Transaction{}
	for _, row := range b.Rows {
		if b.IsPayment(&row) && b.includedStill(row) > 0 {
			months[MonthOf(row.Date)] = append(months[MonthOf(row.Date)], row)
		}
	}
	if !slices.ContainsFunc(slices.Collect(maps.Values(months)), func(rows []domain.Transaction) bool { return len(rows) > 1 }) {
		return nil
	}
	for _, rows := range months {
		slices.SortFunc(rows, ComparePayments)
	}
	order := slices.Sorted(maps.Keys(months))
	out := map[string]domain.Transaction{}
	// last is the last due date that was paid. When the debt was confirmed before the first payment, those up to
	// that day are done with, but nobody knows of one on the day itself.
	var last time.Time
	if first := months[order[0]][0]; !b.Confirmed.IsZero() && !b.confirmedAfter(first) {
		last = previous(b.Account.DueDayOfMonth, b.Confirmed)
	}
	for i, month := range order {
		rows := months[month]
		if due, serves := b.serves(rows[0], last); serves {
			last = due
		} else {
			last = b.dueAfter(last)
		}
		n := 0
		for _, row := range rows[1:] {
			due, serves := b.serves(row, last)
			if !serves {
				continue
			}
			if i+1 < len(order) {
				if _, needs := b.serves(months[order[i+1]][0], due); !needs {
					break
				}
			}
			last = due
			n++
			if !b.confirmedAfter(row) && !b.chargedFor(row, due) {
				out[secondKey(month, n)] = row
			}
		}
	}
	return out
}

// serves returns the due date that a payment is for when last was the last one paid, and false when it is for
// none that is open.
func (b *Book) serves(payment domain.Transaction, last time.Time) (time.Time, bool) {
	p := Payments{account: b.Account}
	at := dateutil.CalendarDayUTC(payment.Date)
	due := bills.NextDue(b.Account.DueDayOfMonth, at)
	if at.Before(p.opens(due)) {
		due = previous(b.Account.DueDayOfMonth, due)
	}
	if before := previous(b.Account.DueDayOfMonth, due); !last.IsZero() && last.Before(before) {
		return before, true
	}
	return due, last.Before(due)
}

func (b *Book) dueAfter(due time.Time) time.Time {
	return bills.NextDue(b.Account.DueDayOfMonth, due.AddDate(0, 0, 1))
}

// chargedFor reports whether the lender charged the taxes and insurance of a second payment: in the month of
// its due date, or next to those of the first one in its own month.
func (b *Book) chargedFor(payment domain.Transaction, due time.Time) bool {
	part := b.includedStill(payment)
	if MonthOf(due) != MonthOf(payment.Date) && b.Charged(due, -part) {
		return true
	}
	charges := 0
	for _, row := range b.Rows {
		only := Book{Account: b.Account, Rows: []domain.Transaction{row}, convention: b.convention}
		if only.Charged(payment.Date, -part) {
			charges++
		}
	}
	return charges > 1
}

// before is the book as it was before some changes to its entries.
func (b *Book) before(changes []Change) *Book {
	out := *b
	out.Rows = slices.Clone(b.Rows)
	for _, c := range changes {
		if c.After != nil {
			out.Rows = slices.DeleteFunc(out.Rows, func(row domain.Transaction) bool { return row.ID == c.After.ID })
		}
		if c.Before != nil && c.Before.AccountID == b.Account.ID {
			out.Rows = append(out.Rows, *c.Before)
		}
	}
	return &out
}

// releaseSeconds takes back the second entries that no payment needs any more, as Release does.
func (b *Book) releaseSeconds(part Part, needed map[string]domain.Transaction) []Booked {
	if part.Prefix != IncludedPrefix || b.Account.PaymentIncludes == nil {
		return nil
	}
	var done []Booked
	for _, key := range b.PartMonths(part, "", true) {
		if _, ok := needed[key]; ok || monthOfKey(key) == key {
			continue
		}
		i := b.Find(part.Prefix + b.Account.ID + "-" + key)
		if i < 0 || b.protected(b.Rows[i]) {
			continue
		}
		entry := b.Rows[i]
		b.Rows = slices.Delete(slices.Clone(b.Rows), i, i+1)
		done = append(done, Booked{Change: Change{Before: &entry}})
	}
	return done
}

// bookSeconds books the second entries that became needed with some changes. Payments from before these were
// entries of their own get none: one that was not needed before the changes is booked only for a new payment, or
// in a month that has its first entry.
func (b *Book) bookSeconds(part Part, needed map[string]domain.Transaction, changes []Change, fresh []domain.Transaction) []Booked {
	if part.Prefix != IncludedPrefix || len(needed) == 0 {
		return nil
	}
	were := b.before(changes).seconds()
	var done []Booked
	for _, key := range slices.Sorted(maps.Keys(needed)) {
		payment := needed[key]
		id, first := part.Prefix+b.Account.ID+"-"+key, part.Prefix+b.Account.ID+"-"+monthOfKey(key)
		isNew := slices.ContainsFunc(fresh, func(row domain.Transaction) bool { return row.ID == payment.ID })
		if _, before := were[key]; before || b.Find(id) >= 0 || b.Included(payment) == 0 || !isNew && b.Find(first) < 0 {
			continue
		}
		entry := domain.Transaction{ID: id, AccountID: b.Account.ID, Date: payment.Date, Amount: b.Stored(-b.Included(payment))}
		b.Rows = append(b.Rows, entry)
		done = append(done, Booked{Change: Change{After: &entry}, Payment: &payment})
	}
	return done
}
