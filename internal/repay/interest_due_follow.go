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
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

// interestDelta captures what a batch of changes means for due-date interest anchors.
type interestDelta struct {
	edited, asked, freshPay map[string]bool
	deleted                 map[string]bool // the entries that the changes take away
	movedEntry              map[string]domain.Transaction
	wasByKey, wasByPay      map[string]int
	earliest                string
	marked                  []Booked
	// stoodFor has the entry that stood for a due date before the changes.
	stoodFor map[time.Time]string
	// skipped are the due dates that an older version left to the next payment, because their month had interest already.
	skipped map[time.Time]bool
	// from is the first day that something was changed on, as far as it is known.
	from time.Time
}

func (b *Book) scanInterestChanges(beforePlan, nowPlan *duePlan, changes []Change, scope Scope) interestDelta {
	before := beforePlan.book
	were, are := beforePlan.anchors, nowPlan.anchors
	d := interestDelta{
		edited: map[string]bool{}, asked: map[string]bool{}, freshPay: map[string]bool{}, deleted: map[string]bool{},
		movedEntry: map[string]domain.Transaction{},
		wasByKey:   make(map[string]int, len(were)),
		wasByPay:   make(map[string]int, len(were)),
		earliest:   scope.From,
		from:       b.changedFrom(changes, scope),
		stoodFor:   beforePlan.entriesByDue(),
		skipped:    beforePlan.skippedDues(),
	}
	d.touchDueFrom(scope.From, were)
	d.touchDueFrom(scope.From, are)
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
		if c.After == nil {
			d.deleted[c.Before.ID] = true
		}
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
			d.movedEntry[c.After.ID] = beforePlan.book.Rows[i]
		}
		d.freshPay[c.After.ID] = true
	} else if d.stoodFor[oldA.due] != "" || beforePlan.legacySameMonthSkipped(oldIdx) {
		d.freshPay[c.After.ID] = true
	} else if free, err := beforePlan.wasFreeAt(oldIdx); err == nil && free {
		d.freshPay[c.After.ID] = true
	}
}

func (b *Book) reconcileShiftedAnchors(beforePlan, nowPlan *duePlan, wasByFrom map[string]int, d *interestDelta, touch func(string)) {
	are := nowPlan.anchors
	paidBy := make(map[string]string, len(are))
	for i := range are {
		paidBy[are[i].key] = are[i].payment.ID
	}
	for _, oldA := range beforePlan.anchors {
		id, paid := paidBy[oldA.key]
		if !paid {
			touch(oldA.key)
		}
		if id != oldA.payment.ID {
			d.touchDay(oldA.payment)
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
				d.touchDay(a.payment)
			} else if i+1 < len(are) && dateutil.CalendarDayUTC(a.payment.Date).Equal(dateutil.CalendarDayUTC(are[i+1].payment.Date)) {
				payDay := dateutil.CalendarDayUTC(a.payment.Date)
				_, oldOnDay := beforePlan.anchorShare(oldIdx, payDay)
				_, nowOnDay := nowPlan.anchorShare(i, payDay)
				if oldOnDay != nowOnDay {
					touch(are[i+1].key)
					d.touchDay(a.payment)
				}
			}
		}
		if d.skipped[a.due] && a.entry != "" && !nowPlan.protects(a.entry) {
			a.entry = "" // that of another payment, and the next one pays for this due date
			continue
		}
		if hadPay && a.entry != "" && oldA.entry == "" && d.leaves(a.payment.Date) && !nowPlan.protects(a.entry) {
			a.entry = "" // the payment of that entry is gone, and this one had none before
			continue
		}
		canonical := ShareID(InterestPrefix, b.Account.ID, a.due)
		if a.entry != "" && a.entry != canonical {
			keptLegacy := hadPay && oldA.entry == a.entry && oldA.key == a.key
			keptSuffixed := b.otherIDs[canonical] && IsShareFor(InterestPrefix, b.Account.ID, a.key, a.entry)
			if !keptLegacy && !keptSuffixed {
				if at := nowPlan.findRow(a.entry); at >= 0 && !Protected(b.Rows[at]) {
					if idx := beforePlan.findRow(a.entry); idx >= 0 {
						d.movedEntry[a.payment.ID] = beforePlan.book.Rows[idx]
					}
					a.entry = ""
					d.freshPay[a.payment.ID] = true
					touch(a.key)
				}
			}
		}
		// A due date that had interest keeps it, whatever entry stood for it. One that a person deletes does not come back.
		entry := d.stoodFor[a.due]
		if hadPay && oldA.key != a.key && d.skipped[oldA.due] {
			d.freshPay[a.payment.ID] = true
		}
		if of := cmp.Or(oldA.entry, d.stoodFor[oldA.due]); hadPay && of != "" && oldA.key != a.key {
			entry = of
		} else if a.entry != "" || d.deleted[entry] {
			entry = ""
		}
		if entry != "" || hadPay && a.entry == "" && !d.deleted[d.stoodFor[a.due]] && beforePlan.wasSecond(oldIdx, *a) {
			touch(a.key)
			if idx := beforePlan.findRow(entry); idx >= 0 {
				d.movedEntry[a.payment.ID] = beforePlan.book.Rows[idx]
			}
			d.freshPay[a.payment.ID] = true
		}
	}
}

// reaches reports whether the interest of a payment for a due date can be another one after the changes: the due date or
// the payment is from the first changed month on, or the payment came after one whose interest changes. That one can be
// for a later due date.
func (d *interestDelta) reaches(due string, payment time.Time) bool {
	return d.earliest != "" && (due >= d.earliest || MonthOf(payment) >= d.earliest || !d.from.IsZero() && !d.leaves(payment))
}

// wasSecond reports whether the first payment for a due date was a second one for another due date, which cost nothing.
// Where that one has no interest although it costs some, nothing was booked with its payments, and it stays so.
func (p *duePlan) wasSecond(idx int, now interestAnchor) bool {
	was := p.anchors[idx]
	if was.key == now.key || was.payment.ID == now.payment.ID {
		return false
	}
	free, err := p.wasFreeAt(idx)
	return err == nil && free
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
	nowPlan.passOn(d)
	done := append(d.marked, nowPlan.dropUnclaimed(d)...)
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

// dropUnclaimed takes away the entries that stand for nothing. Those of an older version that have no anchor stay until
// something before them is changed. Then what they stand for is charged with the payments that are for it.
func (p *duePlan) dropUnclaimed(d interestDelta) []Booked {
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
	p.extra = slices.DeleteFunc(p.extra, func(id string) bool {
		entry := b.Rows[p.findRow(id)]
		claimed[id] = d.leaves(entry.Date)
		return !claimed[id] && !Protected(entry)
	})
	p.startLedger()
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
		if !(scope.All || d.asked[a.entry] || d.reaches(a.key, a.payment.Date)) {
			continue
		}
		idx := p.findRow(a.entry)
		if idx < 0 {
			continue
		}
		entry := b.Rows[idx]
		if Protected(entry) || b.confirmedAfter(entry) || b.confirmedAfter(a.payment) || d.leaves(entry.Date) && d.leaves(a.payment.Date) {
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
		if d.edited[a.entry] || !d.asked[a.entry] && d.leaves(a.payment.Date) && d.leaves(b.Rows[p.findRow(a.entry)].Date) {
			return nil, nil
		}
		if scope.All || d.asked[a.entry] || d.reaches(a.key, a.payment.Date) {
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
	left := d.skipped[a.due]
	if left && p.legacySameMonthSkipped(i) {
		return nil, nil // the next payment pays for it
	}
	hasFresh := slices.ContainsFunc(a.from, func(row domain.Transaction) bool { return d.freshPay[row.ID] })
	shouldBook := hasFresh || left
	if !shouldBook && (scope.All && hadAny || !scope.All && d.reaches(a.key, a.payment.Date)) {
		free, err := beforePlan.wasFreeAnchor(d, *a)
		if err != nil {
			return nil, err
		}
		shouldBook = free
	}
	if !shouldBook {
		return nil, nil
	}
	if hasFresh && !left {
		if prevIdx, ok := d.wasByKey[a.key]; ok && beforePlan.anchors[prevIdx].entry == "" && !beforePlan.book.confirmedAfter(beforePlan.anchors[prevIdx].payment) {
			if c, err := beforePlan.chargeAt(prevIdx, ""); err == nil && c.amount > 0 {
				return nil, nil
			}
		}
	}
	entry, err := p.bookAt(i, d.movedEntry[a.payment.ID])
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

// bookAt creates the interest entry for anchors[idx], carrying user-authored metadata from moved
// when the entry is shifting from an earlier due-date ID.
func (p *duePlan) bookAt(idx int, moved domain.Transaction) (*domain.Transaction, error) {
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
	draft := domain.Transaction{ID: id, AccountID: b.Account.ID, Date: a.payment.Date}
	carryShareMeta(&draft, moved)
	entry, err := txnlinks.WithAmount(draft, b.Stored(-c.amount))
	if err != nil {
		return nil, err
	}
	b.Rows = append(b.Rows, entry)
	a.entry = id
	p.noteAdded(entry)
	return &entry, nil
}

// carryShareMeta copies user-authored metadata (payee, description, note, tags, category, splits,
// members, custom fields, attachments, report flags) from a shifted share entry onto its
// replacement without copying identity, date, amount, clearing, or share-source fields.
func carryShareMeta(dst *domain.Transaction, src domain.Transaction) {
	if src.ID == "" {
		return
	}
	dst.Payee = src.Payee
	dst.Desc = src.Desc
	dst.CategoryID = src.CategoryID
	dst.Note = src.Note
	dst.Tags = slices.Clone(src.Tags)
	dst.MemberIDs = slices.Clone(src.MemberIDs)
	dst.MemberID = src.MemberID
	dst.Custom = maps.Clone(src.Custom)
	dst.Attachments = slices.Clone(src.Attachments)
	dst.Reviewed = src.Reviewed
	dst.Filing = src.Filing
	dst.ExcludeFromReports = src.ExcludeFromReports
	if src.HasSplits() {
		dst.Splits = slices.Clone(src.Splits)
	}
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
