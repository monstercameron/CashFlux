// SPDX-License-Identifier: MIT

package repay

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

// Part is a piece of the payments of a loan that is booked as an entry of its own.
type Part struct {
	// Prefix starts the id of its entries.
	Prefix string
}

// The parts of a payment. The included one, taxes and insurance, is brought up to date first, so that the interest
// sees it.
var (
	InterestPart = Part{InterestPrefix}
	IncludedPart = Part{IncludedPrefix}
)

// PartMonths returns the months with an entry of a part, in order: from earliest on, or every one
// when all is set. Without either there are none.
func (b *Book) PartMonths(part Part, earliest string, all bool) []string {
	months := map[string]bool{}
	if all || earliest != "" {
		for _, row := range b.Rows {
			if key, ok := strings.CutPrefix(row.ID, part.Prefix+b.Account.ID+"-"); ok {
				if month := monthOfKey(key); all || month >= earliest {
					months[month] = true
				}
			}
		}
	}
	return slices.Sorted(maps.Keys(months))
}

// Anchor returns the payment of a month that its interest belongs to: the earliest one.
func (b *Book) Anchor(month string) (domain.Transaction, bool) {
	if b.byDue() {
		return b.anchorByDue(month)
	}
	want := monthOfKey(month)
	var first domain.Transaction
	found := false
	for _, row := range b.Rows {
		if MonthOf(row.Date) == want && b.IsPayment(&row) && (!found || ComparePayments(row, first) < 0) {
			first, found = row, true
		}
	}
	return first, found
}

// ComparePayments orders payments by day, and those of one day by id.
func ComparePayments(x, y domain.Transaction) int {
	return cmp.Or(x.Date.Compare(y.Date), strings.Compare(x.ID, y.ID))
}

// Restate works out the interest of a month anew, from the payments and the balance as they
// are in the book now, and changes the book accordingly. It returns the entry before and after, both
// nil when it stays as it is, and only after nil when the charge of the lender takes its place. One that
// comes to nothing, as with a rate of zero, stays with an amount of zero: a month without an entry counts as
// one from before interest was booked, and would not get it back with the rate. An entry stays when a
// person corrected it, when it was matched with a statement or turned into a transfer, and when the
// debt was confirmed after it. Saving a change and previewing one both go by this.
func (b *Book) Restate(part Part, month string) (before, after *domain.Transaction, err error) {
	b.cachedPlan = nil
	if part == InterestPart && b.byDue() {
		return b.restateByDue(month)
	}
	i := b.FindShare(part.Prefix, month)
	if i < 0 {
		return nil, nil, nil
	}
	entry := b.Rows[i]
	if Protected(entry) || b.confirmedAfter(entry) {
		return nil, nil, nil
	}
	payment, ok := b.Anchor(month)
	if !ok || b.confirmedAfter(payment) {
		return nil, nil, nil
	}
	without := *b
	without.Rows = slices.Delete(slices.Clone(b.Rows), i, i+1)
	now, err := without.charge(dateutil.CalendarDayUTC(payment.Date))
	if err != nil {
		return nil, nil, err
	}
	return b.applyRestate(i, payment.Date, now)
}

// applyRestate writes the recalculated interest charge back onto b.Rows[i], removing the entry when
// the lender covered every month, and returning nil, nil when nothing changed.
func (b *Book) applyRestate(i int, payDate time.Time, now charge) (*domain.Transaction, *domain.Transaction, error) {
	entry := b.Rows[i]
	if len(now.rates) == 0 {
		b.Rows = slices.Delete(slices.Clone(b.Rows), i, i+1)
		return &entry, nil, nil
	}
	updated, err := txnlinks.WithAmount(entry, b.Stored(-now.amount))
	if err != nil {
		return nil, nil, err
	}
	updated.Date = payDate
	if entry.Amount == updated.Amount && entry.Date.Equal(updated.Date) && entry.SplitsReconcile() {
		return nil, nil, nil
	}
	b.Rows[i] = updated
	return &entry, &updated, nil
}

func (b *Book) confirmedAfter(row domain.Transaction) bool {
	return dateutil.CalendarDayUTC(row.Date).Before(b.Confirmed)
}
