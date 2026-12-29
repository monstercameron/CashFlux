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

// interestDelta captures what a batch of changes means for due-date interest anchors.
type interestDelta struct {
	edited, asked, freshPay map[string]bool
	movedSplits             map[string][]domain.CategorySplit
	wasByKey, wasByPay      map[string]int
	earliest                string
	marked                  []Booked
}

func (b *Book) scanInterestChanges(beforePlan, nowPlan *duePlan, changes []Change, scope Scope) interestDelta {
	before := beforePlan.book
	were, are := beforePlan.anchors, nowPlan.anchors
	d := interestDelta{
		edited: map[string]bool{}, asked: map[string]bool{}, freshPay: map[string]bool{},
		movedSplits: map[string][]domain.CategorySplit{},
		wasByKey:    make(map[string]int, len(were)),
		wasByPay:    make(map[string]int, len(were)),
		earliest:    scope.From,
	}
	touch := func(m string) {
		if m != "" && (d.earliest == "" || m < d.earliest) {
			d.earliest = m
		}
	}
	wasByFrom, areByPay := map[string]int{}, map[string]int{}
	for i, a := range were {
		d.wasByKey[a.key] = i
		d.wasByPay[a.payment.ID] = i
		for _, row := range a.from {
			wasByFrom[row.ID] = i
		}
	}
	for i, a := range are {
		areByPay[a.payment.ID] = i
	}
	prefix := InterestPrefix + b.Account.ID + "-"
	for _, c := range changes {
		wasPay, isPay := before.IsPayment(c.Before), b.IsPayment(c.After)
		if isPay && !wasPay {
			d.freshPay[c.After.ID] = true
		}
		if wasPay {
			b.scanRemovedOrMovedPayment(beforePlan, wasByFrom, areByPay, are, c, isPay, &d, touch)
		}
		if isPay {
			if idx, ok := areByPay[c.After.ID]; ok {
				touch(are[idx].key)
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
	b.reconcileShiftedAnchors(beforePlan, nowPlan, wasByFrom, &d, touch)
	return d
}

func (b *Book) scanRemovedOrMovedPayment(beforePlan *duePlan, wasByFrom, areByPay map[string]int, are []interestAnchor, c Change, isPay bool, d *interestDelta, touch func(string)) {
	oldIdx, ok := wasByFrom[c.Before.ID]
	if !ok {
		return
	}
	oldA := beforePlan.anchors[oldIdx]
	touch(oldA.key)
	if !isPay {
		return
	}
	newIdx, hasNew := areByPay[c.After.ID]
	if hasNew && oldA.key == are[newIdx].key {
		return
	}
	if oldA.entry != "" {
		if i := beforePlan.findRow(oldA.entry); i >= 0 {
			d.movedSplits[c.After.ID] = beforePlan.book.Rows[i].Splits
		}
		d.freshPay[c.After.ID] = true
	} else if free, err := beforePlan.wasFreeAt(oldIdx); err == nil && free {
		d.freshPay[c.After.ID] = true
	}
}

func (b *Book) reconcileShiftedAnchors(beforePlan, nowPlan *duePlan, wasByFrom map[string]int, d *interestDelta, touch func(string)) {
	are := nowPlan.anchors
	areByKey, claimed := make(map[string]bool, len(are)), make(map[string]bool, len(are))
	for i := range are {
		areByKey[are[i].key], claimed[are[i].entry] = true, true
	}
	for _, oldA := range beforePlan.anchors {
		if !areByKey[oldA.key] {
			touch(oldA.key)
		}
	}
	for i := range are {
		a := &are[i]
		oldIdx, hadPay := wasByFrom[a.payment.ID]
		var oldA interestAnchor
		if hadPay {
			oldA = beforePlan.anchors[oldIdx]
			if oldA.key != a.key || !oldA.firstDue.Equal(a.firstDue) || oldA.payment.ID != a.payment.ID {
				touch(oldA.key)
				touch(a.key)
			} else if i+1 < len(are) && dateutil.CalendarDayUTC(a.payment.Date).Equal(dateutil.CalendarDayUTC(are[i+1].payment.Date)) {
				payDay := dateutil.CalendarDayUTC(a.payment.Date)
				_, oldOnDay := beforePlan.anchorShare(oldIdx, payDay)
				_, nowOnDay := nowPlan.anchorShare(i, payDay)
				if oldOnDay != nowOnDay {
					touch(are[i+1].key)
				}
			}
		}
		canonical := ShareID(InterestPrefix, b.Account.ID, a.due)
		if a.entry != "" && a.entry != canonical {
			keptLegacy := hadPay && oldA.entry == a.entry && oldA.key == a.key
			keptSuffixed := b.otherIDs[canonical] && IsShareFor(InterestPrefix, b.Account.ID, a.key, a.entry)
			if !keptLegacy && !keptSuffixed {
				if at := nowPlan.findRow(a.entry); at >= 0 && !Protected(b.Rows[at]) {
					if idx := beforePlan.findRow(a.entry); idx >= 0 {
						d.movedSplits[a.payment.ID] = beforePlan.book.Rows[idx].Splits
					}
					a.entry = ""
					d.freshPay[a.payment.ID] = true
					touch(a.key)
				}
			}
		}
		// The entry of an older version, or one from before an Undo, is named by another month. When the due date of that
		// month gets its payment it takes the entry, and this one is charged anew. An entry that a person deleted is
		// claimed by nobody and does not come back.
		lost := a.entry == "" && claimed[oldA.entry]
		if hadPay && oldA.entry != "" && (oldA.key != a.key || lost) {
			touch(a.key)
			if idx := beforePlan.findRow(oldA.entry); idx >= 0 {
				d.movedSplits[a.payment.ID] = beforePlan.book.Rows[idx].Splits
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
	var beforePlan *duePlan
	var err error
	if scope.Was != nil && scope.wasPlan.matchesBook(before) {
		beforePlan = scope.wasPlan.cloneForRead(before)
	} else if beforePlan, err = before.newDuePlan(); err != nil {
		return nil, err
	}
	var nowPlan *duePlan
	if len(changes) == 1 && changes[0].Before == nil && changes[0].After != nil && b.IsPayment(changes[0].After) {
		var ok bool
		if nowPlan, ok, err = b.extendDuePlan(beforePlan, *changes[0].After); err != nil {
			return nil, err
		} else if !ok {
			nowPlan = nil
		}
	}
	if nowPlan == nil {
		if nowPlan, err = b.newDuePlan(); err != nil {
			return nil, err
		}
	}
	d := b.scanInterestChanges(beforePlan, nowPlan, changes, scope)
	done := append(d.marked, nowPlan.dropUnclaimed()...)
	nowPlan.parkStale(d, scope)
	hadAny := len(nowPlan.interestIDs) > 0
	for i := range nowPlan.anchors {
		got, err := nowPlan.syncAnchor(beforePlan, i, d, scope, hadAny)
		if err != nil {
			return nil, err
		}
		done = append(done, got...)
	}
	if scope.outPlan != nil {
		*scope.outPlan = nowPlan
	}
	return done, nil
}

func (p *duePlan) dropUnclaimed() []Booked {
	if len(p.interestIDs) == 0 {
		return nil
	}
	b := p.book
	claimed := make(map[string]bool, len(p.anchors))
	for _, a := range p.anchors {
		if a.entry != "" {
			claimed[a.entry] = true
		}
	}
	drop := map[string]bool{}
	for _, id := range p.interestIDs {
		if !claimed[id] {
			if idx := p.findRow(id); idx >= 0 && !Protected(b.Rows[idx]) {
				drop[id] = true
			}
		}
	}
	if len(drop) == 0 {
		return nil
	}
	var done []Booked
	kept := make([]domain.Transaction, 0, len(b.Rows)-len(drop))
	for _, row := range b.Rows {
		if drop[row.ID] {
			entry := row
			done = append(done, Booked{Change: Change{Before: &entry}})
			continue
		}
		kept = append(kept, row)
	}
	b.Rows = kept
	p.rebuildRowIndex()
	return done
}

// parkStale removes any mutable claimed interest entry whose stored date is earlier than its
// anchor's current payment date from dayBalance until restateAt moves and recalculates it.
// Otherwise an earlier anchor processed first in the loop would count the stale entry in its
// starting balance (for example when removing an early payment splits a combined due-date entry
// across two later payments while the old entry is still dated on the removed payment's day).
func (p *duePlan) parkStale(d interestDelta, scope Scope) {
	b := p.book
	for _, a := range p.anchors {
		if a.entry == "" || d.edited[a.entry] {
			continue
		}
		if !(scope.All || d.asked[a.entry] || d.earliest != "" && (a.key >= d.earliest || MonthOf(a.payment.Date) >= d.earliest)) {
			continue
		}
		idx := p.findRow(a.entry)
		if idx < 0 {
			continue
		}
		entry := b.Rows[idx]
		if Protected(entry) || b.confirmedAfter(entry) || b.confirmedAfter(a.payment) {
			continue
		}
		if !dateutil.CalendarDayUTC(entry.Date).Before(dateutil.CalendarDayUTC(a.payment.Date)) {
			continue
		}
		if p.bal == nil {
			p.bal = newDayBalance(b)
		}
		p.bal.set(entry.ID, time.Time{}, money.Money{}, false)
		if p.bal.parked == nil {
			p.bal.parked = map[string]bool{}
		}
		p.bal.parked[entry.ID] = true
	}
}

func (p *duePlan) syncAnchor(beforePlan *duePlan, i int, d interestDelta, scope Scope, hadAny bool) ([]Booked, error) {
	b := p.book
	a := &p.anchors[i]
	if a.entry != "" {
		if d.edited[a.entry] {
			return nil, nil
		}
		if scope.All || d.asked[a.entry] || d.earliest != "" && (a.key >= d.earliest || MonthOf(a.payment.Date) >= d.earliest) {
			was, is, err := p.restateAt(i)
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
	hasFresh := slices.ContainsFunc(a.from, func(row domain.Transaction) bool { return d.freshPay[row.ID] })
	shouldBook := hasFresh
	if !shouldBook && (scope.All && hadAny || !scope.All && d.earliest != "" && (a.key >= d.earliest || MonthOf(a.payment.Date) >= d.earliest)) {
		free, err := beforePlan.wasFreeAnchor(d, *a)
		if err != nil {
			return nil, err
		}
		shouldBook = free
	}
	if !shouldBook {
		return nil, nil
	}
	if hasFresh {
		if prevIdx, ok := d.wasByKey[a.key]; ok && beforePlan.anchors[prevIdx].entry == "" && !beforePlan.book.confirmedAfter(beforePlan.anchors[prevIdx].payment) {
			if c, err := beforePlan.chargeAt(prevIdx, ""); err == nil && c.amount > 0 {
				return nil, nil
			}
		}
	}
	entry, err := p.bookAt(i, d.movedSplits[a.payment.ID])
	if err != nil || entry == nil {
		return nil, err
	}
	return []Booked{{Change: Change{After: entry}, Payment: &a.payment}}, nil
}

func (p *duePlan) wasFreeAnchor(d interestDelta, a interestAnchor) (bool, error) {
	if !p.book.Account.IsInstallment() {
		return false, nil
	}
	idx, ok := d.wasByKey[a.key]
	if !ok {
		idx, ok = d.wasByPay[a.payment.ID]
	}
	if !ok {
		return false, nil
	}
	return p.wasFreeAt(idx)
}

func (p *duePlan) wasFreeAt(idx int) (bool, error) {
	if !p.book.Account.IsInstallment() {
		return false, nil
	}
	c, err := p.chargeAt(idx, "")
	return err == nil && c.amount <= 0, err
}

// bookAt creates the interest entry for anchors[idx].
func (p *duePlan) bookAt(idx int, split []domain.CategorySplit) (*domain.Transaction, error) {
	b := p.book
	a := &p.anchors[idx]
	c, err := p.chargeAt(idx, "")
	if err != nil || c.amount <= 0 {
		return nil, err
	}
	id := ShareID(InterestPrefix, b.Account.ID, a.due)
	for n := 1; p.findRow(id) >= 0 || b.otherIDs[id]; n++ {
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
	p.noteAdded(entry)
	return &entry, nil
}

// restateAt recalculates anchors[idx]'s claimed interest entry in place, keeping its existing ID.
func (p *duePlan) restateAt(idx int) (before, after *domain.Transaction, err error) {
	b := p.book
	a := &p.anchors[idx]
	i := p.findRow(a.entry)
	if i < 0 {
		return nil, nil, nil
	}
	entry := b.Rows[i]
	if Protected(entry) || b.confirmedAfter(entry) || b.confirmedAfter(a.payment) {
		return nil, nil, nil
	}
	now, err := p.chargeAt(idx, entry.ID)
	if err != nil {
		return nil, nil, err
	}
	before, after, err = b.applyRestate(i, a.payment.Date, now)
	if err != nil || before == nil {
		return before, after, err
	}
	if after == nil {
		a.entry = ""
		p.noteDeleted(*before)
	} else {
		p.noteUpdated(*before, *after)
	}
	return before, after, nil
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
	for _, a := range plan.anchors {
		if a.key == target || IsShareFor(InterestPrefix, b.Account.ID, target, a.entry) {
			return a.payment, true
		}
	}
	return domain.Transaction{}, false
}

// restateByDue recalculates the interest entry keyed by month for a loan with a due day.
func (b *Book) restateByDue(month string) (*domain.Transaction, *domain.Transaction, error) {
	plan, err := b.newDuePlan()
	if err != nil {
		return nil, nil, err
	}
	target := monthOfKey(month)
	for i, a := range plan.anchors {
		if a.entry != "" && (a.key == target || IsShareFor(InterestPrefix, b.Account.ID, target, a.entry)) {
			return plan.restateAt(i)
		}
	}
	return nil, nil, nil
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
		if a.entry != "" || b.left.interest[a.key] || b.left.interest[MonthOf(a.payment.Date)] || b.confirmedAfter(a.payment) {
			continue
		}
		entry, err := plan.bookAt(idx, nil)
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
			for _, a := range plan.anchors {
				if a.key == month && a.entry != "" {
					if i := plan.findRow(a.entry); i >= 0 {
						return i
					}
				}
			}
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
