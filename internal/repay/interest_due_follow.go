// SPDX-License-Identifier: MIT

package repay

import (
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

// interestDelta captures what changes mean for due-date interest anchors.
type interestDelta struct {
	edited, asked, freshPay map[string]bool
	movedSplits             map[string][]domain.CategorySplit
	earliest                string
	marked                  []Booked
}

func (b *Book) scanInterestChanges(before *Book, were, are []interestAnchor, changes []Change, scope Scope) interestDelta {
	d := interestDelta{
		edited: map[string]bool{}, asked: map[string]bool{}, freshPay: map[string]bool{},
		movedSplits: map[string][]domain.CategorySplit{}, earliest: scope.From,
	}
	touch := func(m string) {
		if m != "" && (d.earliest == "" || m < d.earliest) {
			d.earliest = m
		}
	}
	wasByPay, areByPay := map[string]interestAnchor{}, map[string]interestAnchor{}
	for _, a := range were {
		for _, row := range a.from {
			wasByPay[row.ID] = a
		}
	}
	for _, a := range are {
		areByPay[a.payment.ID] = a
	}
	prefix := InterestPrefix + b.Account.ID + "-"
	for _, c := range changes {
		wasPay, isPay := before.IsPayment(c.Before), b.IsPayment(c.After)
		if isPay && !wasPay {
			d.freshPay[c.After.ID] = true
		}
		if wasPay {
			b.scanRemovedOrMovedPayment(before, were, wasByPay, areByPay, c, isPay, &d, touch)
		}
		if isPay {
			if newA, ok := areByPay[c.After.ID]; ok {
				touch(newA.key)
			}
		}
		if c.After != nil && c.After.AccountID == b.Account.ID && strings.HasPrefix(c.After.ID, prefix) {
			if askedForEstimate(c) {
				d.asked[c.After.ID] = true
			} else if d.edited[c.After.ID] = true; !scope.again {
				d.marked = append(d.marked, b.markPersonShare(c)...)
			}
		}
		d.earliest = earliestOf(b.Account.ID, c, d.earliest)
	}
	b.reconcileShiftedAnchors(before, wasByPay, are, &d, touch)
	return d
}

func (b *Book) scanRemovedOrMovedPayment(before *Book, were []interestAnchor, wasByPay, areByPay map[string]interestAnchor, c Change, isPay bool, d *interestDelta, touch func(string)) {
	oldA, ok := wasByPay[c.Before.ID]
	if !ok {
		return
	}
	touch(oldA.key)
	if !isPay {
		return
	}
	if newA, hasNew := areByPay[c.After.ID]; !hasNew || oldA.key != newA.key {
		if oldA.entry != "" {
			if i := before.Find(oldA.entry); i >= 0 {
				d.movedSplits[c.After.ID] = before.Rows[i].Splits
			}
			d.freshPay[c.After.ID] = true
		} else if free, err := b.wasFreeDue(before, were, oldA); err == nil && free {
			d.freshPay[c.After.ID] = true
		}
	}
}

func (b *Book) reconcileShiftedAnchors(before *Book, wasByPay map[string]interestAnchor, are []interestAnchor, d *interestDelta, touch func(string)) {
	for i := range are {
		a := &are[i]
		oldA, hadPay := wasByPay[a.payment.ID]
		if hadPay && oldA.key != a.key {
			touch(oldA.key)
			touch(a.key)
		}
		if a.entry != "" && a.entry != ShareID(InterestPrefix, b.Account.ID, a.due) {
			keptLegacy := hadPay && oldA.entry == a.entry && oldA.key == a.key
			if !keptLegacy {
				if at := b.Find(a.entry); at >= 0 && !Protected(b.Rows[at]) {
					if idx := before.Find(a.entry); idx >= 0 {
						d.movedSplits[a.payment.ID] = before.Rows[idx].Splits
					}
					a.entry = ""
					d.freshPay[a.payment.ID] = true
					touch(a.key)
				}
			}
		}
		if hadPay && oldA.key != a.key && oldA.entry != "" {
			if idx := before.Find(oldA.entry); idx >= 0 {
				d.movedSplits[a.payment.ID] = before.Rows[idx].Splits
			}
			d.freshPay[a.payment.ID] = true
		}
	}
}

// followInterestDue brings interest entries up to date for a loan with a due day.
func (b *Book) followInterestDue(changes []Change, scope Scope) ([]Booked, error) {
	before := scope.Was
	if before == nil {
		before = b.Before(changes)
	}
	were, err := before.interestAnchors()
	if err != nil {
		return nil, err
	}
	are, err := b.interestAnchors()
	if err != nil {
		return nil, err
	}
	d := b.scanInterestChanges(before, were, are, changes, scope)
	done := append(d.marked, b.dropUnclaimedInterest(are)...)
	hadAny := len(b.PartMonths(InterestPart, "", true)) > 0
	for i := range are {
		got, err := b.syncInterestAnchor(before, were, are, i, d, scope, hadAny)
		if err != nil {
			return nil, err
		}
		done = append(done, got...)
	}
	return done, nil
}

func (b *Book) dropUnclaimedInterest(are []interestAnchor) []Booked {
	prefix := InterestPrefix + b.Account.ID + "-"
	claimed := map[string]bool{}
	for _, a := range are {
		if a.entry != "" {
			claimed[a.entry] = true
		}
	}
	var done []Booked
	for _, row := range slices.Clone(b.Rows) {
		if strings.HasPrefix(row.ID, prefix) && !claimed[row.ID] && !Protected(row) {
			if i := b.Find(row.ID); i >= 0 {
				entry := b.Rows[i]
				b.Rows = slices.Delete(slices.Clone(b.Rows), i, i+1)
				done = append(done, Booked{Change: Change{Before: &entry}})
			}
		}
	}
	return done
}

func (b *Book) syncInterestAnchor(before *Book, were, are []interestAnchor, i int, d interestDelta, scope Scope, hadAny bool) ([]Booked, error) {
	a := &are[i]
	if a.entry != "" {
		if d.edited[a.entry] {
			return nil, nil
		}
		if scope.All || d.asked[a.entry] || d.earliest != "" && (a.key >= d.earliest || MonthOf(a.payment.Date) >= d.earliest) {
			was, is, err := b.restateAnchor(are, i)
			if err != nil || was == nil {
				return nil, err
			}
			return []Booked{{Change: Change{was, is}}}, nil
		}
		return nil, nil
	}
	if b.left.interest[a.key] || b.left.interest[MonthOf(a.payment.Date)] || b.confirmedAfter(a.payment) {
		return nil, nil
	}
	hasFresh := slices.ContainsFunc(a.from, func(p domain.Transaction) bool { return d.freshPay[p.ID] })
	shouldBook := hasFresh
	if !shouldBook && (scope.All && hadAny || !scope.All && d.earliest != "" && (a.key >= d.earliest || MonthOf(a.payment.Date) >= d.earliest)) {
		free, err := b.wasFreeDue(before, were, *a)
		if err != nil {
			return nil, err
		}
		shouldBook = free
	}
	if !shouldBook {
		return nil, nil
	}
	if hasFresh {
		if prevIdx := slices.IndexFunc(were, func(w interestAnchor) bool { return w.key == a.key }); prevIdx >= 0 && were[prevIdx].entry == "" {
			if c, err := before.chargeAnchor(were, prevIdx); err == nil && c.amount > 0 {
				return nil, nil
			}
		}
	}
	entry, err := b.bookAnchor(are, i, d.movedSplits[a.payment.ID])
	if err != nil || entry == nil {
		return nil, err
	}
	return []Booked{{Change: Change{After: entry}, Payment: &a.payment}}, nil
}

// wasFreeDue reports whether an anchor's due date existed before changes and cost zero interest then.
func (b *Book) wasFreeDue(before *Book, were []interestAnchor, a interestAnchor) (bool, error) {
	if !before.Account.IsInstallment() {
		return false, nil
	}
	idx := slices.IndexFunc(were, func(w interestAnchor) bool { return w.key == a.key })
	if idx < 0 {
		idx = slices.IndexFunc(were, func(w interestAnchor) bool { return w.payment.ID == a.payment.ID })
	}
	if idx < 0 {
		return false, nil
	}
	c, err := before.chargeAnchor(were, idx)
	return err == nil && c.amount <= 0, err
}

// bookAnchor creates the interest entry for anchors[idx].
func (b *Book) bookAnchor(anchors []interestAnchor, idx int, split []domain.CategorySplit) (*domain.Transaction, error) {
	a := &anchors[idx]
	c, err := b.chargeAnchor(anchors, idx)
	if err != nil || c.amount <= 0 {
		return nil, err
	}
	id := ShareID(InterestPrefix, b.Account.ID, a.due)
	for n := 1; b.Find(id) >= 0; n++ {
		id = InterestPrefix + b.Account.ID + "-" + includedKey(a.key, n)
	}
	entry, err := txnlinks.WithAmount(domain.Transaction{
		ID: id, AccountID: b.Account.ID, Date: a.payment.Date, Splits: split,
	}, b.Stored(-c.amount))
	if err != nil {
		return nil, err
	}
	b.Rows = append(b.Rows, entry)
	a.entry = id
	return &entry, nil
}

// restateAnchor recalculates anchors[idx]'s claimed interest entry in place, keeping its existing ID.
func (b *Book) restateAnchor(anchors []interestAnchor, idx int) (before, after *domain.Transaction, err error) {
	a := &anchors[idx]
	i := b.Find(a.entry)
	if i < 0 {
		return nil, nil, nil
	}
	entry := b.Rows[i]
	if Protected(entry) || b.confirmedAfter(entry) || b.confirmedAfter(a.payment) {
		return nil, nil, nil
	}
	without := *b
	without.Rows = slices.Delete(slices.Clone(b.Rows), i, i+1)
	now, err := without.chargeAnchor(anchors, idx)
	if err != nil {
		return nil, nil, err
	}
	if len(now.rates) == 0 {
		b.Rows = without.Rows
		a.entry = ""
		return &entry, nil, nil
	}
	updated, err := txnlinks.WithAmount(entry, b.Stored(-now.amount))
	if err != nil {
		return nil, nil, err
	}
	updated.Date = a.payment.Date
	if entry.Amount == updated.Amount && entry.Date.Equal(updated.Date) && entry.SplitsReconcile() {
		return nil, nil, nil
	}
	b.Rows[i] = updated
	return &entry, &updated, nil
}

// interestForPayment returns the interest for one payment on a loan with a due day.
func (b *Book) interestForPayment(payment domain.Transaction) (int64, error) {
	day := dateutil.CalendarDayUTC(payment.Date)
	if payment.ID == "" || !b.IsPayment(&payment) {
		if anchors, err := b.interestAnchors(); err == nil {
			for i, a := range anchors {
				if sameDay(a.payment, payment) {
					c, err := b.chargeAnchor(anchors, i)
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
	anchors, err := work.interestAnchors()
	if err != nil {
		return 0, err
	}
	idx := slices.IndexFunc(anchors, func(a interestAnchor) bool { return a.payment.ID == id })
	if idx < 0 {
		return 0, nil
	}
	c, err := work.chargeAnchor(anchors, idx)
	return c.amount, err
}

// anchorByDue returns the anchor payment for a due-date month key (or an existing claimed entry id).
func (b *Book) anchorByDue(month string) (domain.Transaction, bool) {
	anchors, err := b.interestAnchors()
	if err != nil {
		return domain.Transaction{}, false
	}
	id := InterestPrefix + b.Account.ID + "-" + month
	for _, a := range anchors {
		if a.entry == id || a.key == month {
			return a.payment, true
		}
	}
	return domain.Transaction{}, false
}

// restateByDue recalculates the interest entry keyed by month for a loan with a due day.
func (b *Book) restateByDue(month string) (*domain.Transaction, *domain.Transaction, error) {
	anchors, err := b.interestAnchors()
	if err != nil {
		return nil, nil, err
	}
	id := InterestPrefix + b.Account.ID + "-" + month
	for i, a := range anchors {
		if a.entry == id || a.key == month && a.entry != "" {
			return b.restateAnchor(anchors, i)
		}
	}
	return nil, nil, nil
}

// releaseDue removes an interest entry keyed by month when no due-date anchor needs it.
func (b *Book) releaseDue(month string) []Booked {
	id := InterestPrefix + b.Account.ID + "-" + month
	i := b.Find(id)
	if i < 0 || Protected(b.Rows[i]) {
		return nil
	}
	entry := b.Rows[i]
	if anchors, err := b.interestAnchors(); err == nil {
		for idx, a := range anchors {
			if a.entry == id {
				if now, err := b.chargeAnchor(anchors, idx); err != nil || len(now.rates) > 0 {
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
	anchors, err := b.interestAnchors()
	if err != nil {
		return nil, err
	}
	id := InterestPrefix + b.Account.ID + "-" + month
	var matched []int
	for i, a := range anchors {
		if a.entry == id || a.key == month {
			matched = append(matched, i)
		}
	}
	if len(matched) == 0 {
		for i, a := range anchors {
			if a.entry == "" && MonthOf(a.payment.Date) == month {
				matched = append(matched, i)
			}
		}
	}
	if len(matched) == 0 {
		return b.releaseDue(month), nil
	}
	var done []Booked
	for _, idx := range matched {
		a := anchors[idx]
		if a.entry != "" || b.left.interest[a.key] || b.left.interest[MonthOf(a.payment.Date)] || b.confirmedAfter(a.payment) {
			continue
		}
		entry, err := b.bookAnchor(anchors, idx, nil)
		if err != nil {
			return nil, err
		}
		if entry != nil {
			done = append(done, Booked{Change: Change{After: entry}, Payment: &anchors[idx].payment})
		}
	}
	return done, nil
}

// ShareMonth returns the month key of a loan's interest entry or payment: the due month for a loan
// with a due day, and the calendar month otherwise.
func (b *Book) ShareMonth(row domain.Transaction) string {
	if key, ok := strings.CutPrefix(row.ID, InterestPrefix+b.Account.ID+"-"); ok {
		return monthOfKey(key)
	}
	if b.byDue() && b.IsPayment(&row) {
		if anchors, err := b.interestAnchors(); err == nil {
			for _, a := range anchors {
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
	anchors, err := full.interestAnchors()
	if err != nil {
		return 0, err
	}
	total := int64(0)
	for i := range anchors {
		a := &anchors[i]
		at := dateutil.CalendarDayUTC(a.payment.Date)
		if !at.After(b.Confirmed) || at.After(today) || a.entry != "" || full.legacySameMonthSkipped(anchors, i) {
			continue
		}
		c, err := full.chargeAnchor(anchors, i)
		if err != nil {
			return 0, err
		}
		if c.amount <= 0 {
			continue
		}
		if total, err = money.Add(total, c.amount); err != nil {
			return 0, err
		}
		id := ShareID(InterestPrefix, b.Account.ID, a.due)
		full.Rows = append(full.Rows, domain.Transaction{
			ID: id, AccountID: b.Account.ID, Date: a.payment.Date, Amount: b.Stored(-c.amount),
		})
		a.entry = id
	}
	return total, nil
}

func (b *Book) leavesOutByDue(months, back map[string]bool, side *Book, out map[string]bool) error {
	if !side.Account.IsInstallment() {
		return nil
	}
	anchors, err := side.interestAnchors()
	if err != nil {
		return err
	}
	for i, a := range anchors {
		id := InterestPrefix + b.Account.ID + "-" + a.key
		if a.entry != "" || back[id] || !months[a.key] && !months[MonthOf(a.payment.Date)] {
			continue
		}
		c, err := side.chargeAnchor(anchors, i)
		if err != nil {
			return err
		}
		if c.amount > 0 {
			out[a.key] = true
		}
	}
	return nil
}
