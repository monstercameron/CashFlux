// SPDX-License-Identifier: MIT

package repay

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

// Part is a piece of the payments of a loan that is booked as an entry of its own.
type Part struct {
	// Prefix starts the id of its entries.
	Prefix string
	// Of works the part out for a payment, or returns zero when there is none.
	Of func(b *Book, payment domain.Transaction) (int64, error)
}

// The parts of a payment. The included one is brought up to date first, so that the interest sees it.
var (
	InterestPart = Part{InterestPrefix, (*Book).Interest}
	IncludedPart = Part{IncludedPrefix, func(b *Book, payment domain.Transaction) (int64, error) { return b.Included(payment), nil }}
)

// PartMonths returns the months with an entry of a part, in order: from earliest on, or every one
// when all is set. Without either there are none.
func (b *Book) PartMonths(part Part, earliest string, all bool) []string {
	months := map[string]bool{}
	if all || earliest != "" {
		for _, row := range b.Rows {
			if month, ok := strings.CutPrefix(row.ID, part.Prefix+b.Account.ID+"-"); ok && (all || month >= earliest) {
				months[month] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(months))
}

// Anchor returns the payment of a month that a part belongs to: the earliest one, and for taxes and
// insurance the earliest that contains them, if any does.
func (b *Book) Anchor(part Part, month string) (domain.Transaction, bool) {
	var first, containing domain.Transaction
	hasFirst, hasContaining := false, false
	for _, row := range b.Rows {
		if MonthOf(row.Date) != month || !b.IsPayment(&row) {
			continue
		}
		if !hasFirst || ComparePayments(row, first) < 0 {
			first, hasFirst = row, true
		}
		if part.Prefix == IncludedPrefix && b.includedStill(row) > 0 && (!hasContaining || ComparePayments(row, containing) < 0) {
			containing, hasContaining = row, true
		}
	}
	if hasContaining {
		return containing, true
	}
	return first, hasFirst
}

// ComparePayments orders payments by day, and those of one day by id.
func ComparePayments(x, y domain.Transaction) int {
	return cmp.Or(x.Date.Compare(y.Date), strings.Compare(x.ID, y.ID))
}

// Restate works out the entry of a part in a month anew, from the payments and the balance as they
// are in the book now, and changes the book accordingly. It returns the entry before and after, both
// nil when it stays as it is, and only after nil when the charge of the lender takes its place. One that
// comes to nothing, as with a rate of zero, stays with an amount of zero: a month without an entry counts as
// one from before interest was booked, and would not get it back with the rate. An entry stays when a
// person corrected it, when it was matched with a statement or turned into a transfer, and when the
// debt was confirmed after it. Saving a change and previewing one both go by this.
func (b *Book) Restate(part Part, month string) (before, after *domain.Transaction, err error) {
	i := b.Find(part.Prefix + b.Account.ID + "-" + month)
	if i < 0 {
		return nil, nil, nil
	}
	entry := b.Rows[i]
	if b.protected(entry) || b.confirmedAfter(entry) {
		return nil, nil, nil
	}
	var payment domain.Transaction
	ok := false
	if monthOfKey(month) == month {
		payment, ok = b.Anchor(part, month)
	} else if payment, ok = b.seconds()[month]; !ok && b.Account.PaymentIncludes == nil {
		payment, ok = entry, true // nothing is included any more, so it comes to nothing like the first one
	}
	if !ok || b.confirmedAfter(payment) {
		return nil, nil, nil
	}
	without := *b
	without.Rows = slices.Delete(slices.Clone(b.Rows), i, i+1)
	amount, err := part.Of(&without, payment)
	if err != nil {
		return nil, nil, err
	}
	if part.Prefix == IncludedPrefix {
		amount = b.includedStill(payment)
	}
	if amount > 0 && without.Charged(payment.Date, -amount) {
		b.Rows = without.Rows
		return &entry, nil, nil
	}
	updated, err := txnlinks.WithAmount(entry, b.Stored(-amount))
	if err != nil {
		return nil, nil, err
	}
	updated.Date = payment.Date
	if entry.Amount == updated.Amount && entry.Date.Equal(updated.Date) && entry.SplitsReconcile() {
		return nil, nil, nil
	}
	b.Rows[i] = updated
	return &entry, &updated, nil
}

func (b *Book) confirmedAfter(row domain.Transaction) bool {
	return dateutil.CalendarDayUTC(row.Date).Before(b.Confirmed)
}
