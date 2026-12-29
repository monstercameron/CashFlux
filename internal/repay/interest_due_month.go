// SPDX-License-Identifier: MIT

package repay

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// ratesFor returns the yearly rate of each due date of interest that a payment on day for due will carry.
// For a loan without a due day it falls back to ratesOn(day).
func (b *Book) ratesFor(day, due time.Time) ([]float64, error) { // float: as the account stores them
	return b.ratesForPlan(day, due, nil)
}

func (b *Book) ratesForPlan(day, due time.Time, cached *duePlan) ([]float64, error) { // float: as the account stores them
	day = dateutil.CalendarDayUTC(day)
	if !b.byDue() {
		return b.ratesOn(day)
	}
	if day.Before(b.Confirmed) {
		return nil, nil
	}
	due = ofDebt(b.Account, dateutil.CalendarDayUTC(due))
	var plan *duePlan
	if cached.matchesBook(b) {
		plan = cached.cloneForRead(b)
	} else {
		var err error
		if plan, err = b.newDuePlan(); err != nil {
			return nil, err
		}
	}
	conf := b.confirmedBy(day)
	var firstAfter time.Time
	if !conf.IsZero() {
		firstAfter = b.firstDueAfter(conf)
	}
	if slices.ContainsFunc(plan.anchors, func(a interestAnchor) bool {
		if !a.due.Equal(due) {
			return false
		}
		// An unbooked pre-confirmation early payment for a post-confirmation due date did not
		// charge that due date; a post-confirmation payment completing it still carries its interest.
		if a.entry == "" && !firstAfter.IsZero() && dateutil.CalendarDayUTC(a.payment.Date).Before(conf) && !due.Before(firstAfter) {
			return false
		}
		return true
	}) {
		return nil, nil
	}
	dueMonth := MonthOf(due)
	if slices.ContainsFunc(plan.interestIDs, func(id string) bool { // one that no other payment has
		return IsShareFor(InterestPrefix, b.Account.ID, dueMonth, id) && !plan.claimed(id)
	}) {
		return nil, nil
	}
	plan.anchors = append(plan.anchors, interestAnchor{due: due, key: MonthOf(due), payment: domain.Transaction{Date: day}})
	plan.ledger.anchors = plan.anchors
	c, err := plan.chargeAt(len(plan.anchors)-1, "")
	return c.rates, err
}

// interestForPayment returns the interest for one payment on a loan with a due day.
func (b *Book) interestForPayment(payment domain.Transaction) (int64, error) {
	day := dateutil.CalendarDayUTC(payment.Date)
	if payment.ID == "" || !b.IsPayment(&payment) {
		if plan, err := b.newDuePlan(); err == nil {
			for i, a := range plan.anchors {
				if sameDay(a.payment, payment) {
					c, err := plan.chargeAt(i, "")
					return c.amount, err
				}
			}
		}
	}
	work := *b
	work.Rows = slices.Clone(b.Rows)
	id := payment.ID
	if id == "" || !b.IsPayment(&payment) {
		id = "~query"
		amount := max(int64(1), leastOn(b.Account, day))
		work.Rows = append(work.Rows, domain.Transaction{
			ID: id, AccountID: b.Account.ID, TransferAccountID: "~query",
			Date: day, Amount: b.Stored(amount),
		})
	} else if work.Find(id) < 0 {
		work.Rows = append(work.Rows, payment)
	}
	plan, err := work.newDuePlan()
	if err != nil {
		return 0, err
	}
	idx := slices.IndexFunc(plan.anchors, func(a interestAnchor) bool { return a.payment.ID == id })
	if idx < 0 {
		return 0, nil
	}
	c, err := plan.chargeAt(idx, "")
	return c.amount, err
}

// anchorByDue returns the anchor payment for a due-date month key (or an existing claimed entry id).
func (b *Book) anchorByDue(month string) (domain.Transaction, bool) {
	plan, err := b.newDuePlan()
	if err != nil {
		return domain.Transaction{}, false
	}
	target := monthOfKey(month)
	i := slices.IndexFunc(plan.anchors, func(a interestAnchor) bool { return a.key == target })
	if i < 0 {
		i = slices.IndexFunc(plan.anchors, func(a interestAnchor) bool { return IsShareFor(InterestPrefix, b.Account.ID, target, a.entry) })
	}
	if i < 0 {
		return domain.Transaction{}, false
	}
	return plan.anchors[i].payment, true
}

// restateByDue recalculates the interest entry keyed by month for a loan with a due day.
func (b *Book) restateByDue(month string) (*domain.Transaction, *domain.Transaction, error) {
	plan, err := b.newDuePlan()
	if err != nil {
		return nil, nil, err
	}
	target := monthOfKey(month)
	named := func(a interestAnchor) bool { return IsShareFor(InterestPrefix, b.Account.ID, target, a.entry) }
	i := slices.IndexFunc(plan.anchors, named)
	if i < 0 {
		i = slices.IndexFunc(plan.anchors, func(a interestAnchor) bool { return a.entry != "" && a.key == target })
	}
	if i < 0 {
		return nil, nil, nil
	}
	return plan.restateAt(i)
}

// releaseDue removes an interest entry keyed by month when no due-date anchor needs it.
func (b *Book) releaseDue(month string) []Booked {
	i := b.FindShare(InterestPrefix, month)
	if i < 0 || Protected(b.Rows[i]) {
		return nil
	}
	entry := b.Rows[i]
	id := entry.ID
	if plan, err := b.newDuePlan(); err == nil {
		for idx, a := range plan.anchors {
			if a.entry == id {
				if now, err := plan.chargeAt(idx, ""); err != nil || len(now.rates) > 0 {
					return nil
				}
				break
			}
		}
	}
	b.Rows = slices.Delete(slices.Clone(b.Rows), i, i+1)
	return []Booked{{Change: Change{Before: &entry}}}
}

// repairInterestDue repairs interest for one due-date or payment-month key after merge or Undo.
func (b *Book) repairInterestDue(month string) ([]Booked, error) {
	plan, err := b.newDuePlan()
	if err != nil {
		return nil, err
	}
	target := monthOfKey(month)
	var matched []int
	for i, a := range plan.anchors {
		if a.key == target || IsShareFor(InterestPrefix, b.Account.ID, target, a.entry) {
			matched = append(matched, i)
		}
	}
	if len(matched) == 0 {
		for i, a := range plan.anchors {
			if a.entry == "" && MonthOf(a.payment.Date) == target {
				matched = append(matched, i)
			}
		}
	}
	if len(matched) == 0 {
		return b.releaseDue(month), nil
	}
	var done []Booked
	for _, idx := range matched {
		a := plan.anchors[idx]
		if a.entry != "" || b.left.interest[a.key] || b.left.interest[MonthOf(a.payment.Date)] || b.confirmedAfter(a.payment) || plan.legacySameMonthSkipped(idx) {
			continue
		}
		entry, err := plan.bookAt(idx, domain.Transaction{})
		if err != nil {
			return nil, err
		}
		if entry != nil {
			done = append(done, Booked{Change: Change{After: entry}, Payment: &plan.anchors[idx].payment})
		}
	}
	return done, nil
}

// FindInterestShare returns the index of the interest share entry covering month: on a due-day
// loan this checks the entry claimed by month's anchor first (including legacy payment-month ids),
// falling back to FindShare(InterestPrefix, month).
func (b *Book) FindInterestShare(month string) int {
	if b.byDue() {
		if plan, err := b.newDuePlan(); err == nil {
			named := b.FindShare(InterestPrefix, month)
			for _, a := range plan.anchors {
				if a.key != month {
					continue
				}
				if i := plan.findRow(a.entry); a.entry != "" && i >= 0 {
					return i
				}
				if named >= 0 && plan.claimed(b.Rows[named].ID) {
					return -1 // it has the name of this month and is the interest of another due date
				}
			}
			return named
		}
	}
	return b.FindShare(InterestPrefix, month)
}

// ShareMonth returns the month key of a loan's interest entry or payment: the due month for a loan
// with a due day, and the calendar month otherwise.
func (b *Book) ShareMonth(row domain.Transaction) string {
	if month, ok := ShareMonthOf(InterestPrefix, b.Account.ID, row.ID); ok {
		return month
	}
	if b.byDue() && b.IsPayment(&row) {
		if plan, err := b.newDuePlan(); err == nil {
			for _, a := range plan.anchors {
				if a.payment.ID == row.ID || slices.ContainsFunc(a.from, func(p domain.Transaction) bool { return p.ID == row.ID }) {
					return a.key
				}
			}
		}
	}
	return MonthOf(row.Date)
}

// missingByDue is Book.Missing for a loan with a due day.
func (b *Book) missingByDue(today time.Time) (int64, error) {
	full := *b
	full.Rows = slices.Clone(b.Rows)
	plan, err := full.newDuePlan()
	if err != nil {
		return 0, err
	}
	total := int64(0)
	for i := range plan.anchors {
		a := &plan.anchors[i]
		at := dateutil.CalendarDayUTC(a.payment.Date)
		if !at.After(b.Confirmed) || at.After(today) || a.entry != "" || plan.legacySameMonthSkipped(i) {
			continue
		}
		c, err := plan.chargeAt(i, "")
		if err != nil {
			return 0, err
		}
		if c.amount <= 0 {
			continue
		}
		if total, err = money.Add(total, c.amount); err != nil {
			return 0, err
		}
		entry := domain.Transaction{
			ID: full.FreeShareID(InterestPrefix, a.key), AccountID: b.Account.ID,
			Date: a.payment.Date, Amount: b.Stored(-c.amount),
		}
		full.Rows = append(full.Rows, entry)
		a.entry = entry.ID
		plan.noteAdded(entry)
	}
	return total, nil
}

func (b *Book) leavesOutByDue(months, back map[string]bool, side *Book, out map[string]bool) error {
	if !side.Account.IsInstallment() {
		return nil
	}
	plan, err := side.newDuePlan()
	if err != nil {
		return err
	}
	for i, a := range plan.anchors {
		if a.entry != "" || returnedShare(back, InterestPrefix, b.Account.ID, a.key) || !months[a.key] && !months[MonthOf(a.payment.Date)] {
			continue
		}
		c, err := plan.chargeAt(i, "")
		if err != nil {
			return err
		}
		if c.amount > 0 {
			out[a.key] = true
		}
	}
	return nil
}
