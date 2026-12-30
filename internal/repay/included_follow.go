// SPDX-License-Identifier: MIT

package repay

import (
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

// followIncluded is Follow for taxes and insurance. A due date that gets its regular payment with the changes gets
// its entry, one that no longer has it loses it, and one whose payment moves takes it along with its amount. The
// amount of an entry changes only when it had none, or when somebody gives it back to the app. An entry that a person
// deleted does not come back.
func (b *Book) followIncluded(changes []Change, scope Scope) ([]Booked, error) {
	var done []Booked
	left, edited, asked, arrived := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	earliest := scope.From
	b.lowered = nil
	first, err := b.standing(changes, scope)
	if err != nil {
		return nil, err
	}
	before, were, deleted := first.before, first.were, first.deleted
	for _, c := range changes {
		was, is := before.IsPayment(c.Before), b.IsPayment(c.After)
		if was && is && b.Stated(*c.After) < b.Stated(*c.Before) {
			b.lower(c.After.ID)
		}
		if was && (!is || MonthOf(c.Before.Date) != MonthOf(c.After.Date)) {
			left[MonthOf(c.Before.Date)] = true
		}
		if c.After != nil && b.IsCharge(*c.After) {
			left[MonthOf(c.After.Date)] = true
		}
		if c.After != nil && c.After.AccountID == b.Account.ID {
			if _, ok := b.includedEntry(*c.After); ok && askedForEstimate(c) {
				asked[c.After.ID] = true
			} else if ok {
				if c.Before == nil || c.Before.AccountID != b.Account.ID {
					arrived[c.After.ID] = true
				}
				if edited[c.After.ID] = true; !scope.again {
					done = append(done, b.markPersonShare(c)...)
				}
			}
		}
		earliest = earliestOf(b.Account.ID, c, earliest)
	}
	b.lowerParts(before, were)
	past := map[dueKey]paidDue{}
	for _, paid := range were {
		past[paid.dueKey] = paid
	}
	var are []paidDue
	known := map[string]bool{} // the entries that a due date had
	for _, p := range were {
		known[p.entry] = true
	}
	maps.Copy(known, arrived)
	// settle reads the due dates again and takes back what is of none of them any more. That lowers what was owed at a later
	// payment, so it goes on until nothing is left over.
	settle := func() (err error) {
		for n := -1; n != len(done); {
			n = len(done)
			var taken map[string]bool
			if are, taken, err = b.withEntries(past); err != nil {
				return err
			}
			b.preferArrivedIncluded(are, taken, arrived)
			for _, id := range slices.Sorted(maps.Keys(known)) {
				if id != "" && !taken[id] {
					done = append(done, b.dropIncluded(id)...)
				}
			}
			done = append(done, b.dropLeft(left, taken)...)
			maps.Copy(known, taken)
		}
		return nil
	}
	if err := settle(); err != nil {
		return nil, err
	}
	// What was booked before a payment says whether it pays the loan off, so the due dates are read again after each.
	for i := 0; i < len(are); i++ {
		paid := are[i]
		var booked []Booked
		was, whole := past[paid.dueKey]
		shifted := !whole || was.entry != paid.entry || !sameDay(was.by, paid.by)
		if paid.entry == "" && whole && deleted[was.entry] {
			continue // it never had one, or somebody deleted it
		} else if paid.entry == "" {
			booked, err = b.bookIncluded(paid, b.includedOn(paid.due), nil)
		} else if !edited[paid.entry] && (asked[paid.entry] || shifted || earliest != "" && max(MonthOf(paid.by.Date), MonthOf(paid.due)) >= earliest) {
			booked, err = b.restateIncluded(paid, past, asked[paid.entry])
		}
		if err != nil {
			return nil, err
		}
		if len(booked) == 0 {
			continue
		}
		done = append(done, booked...)
		for _, one := range booked {
			known[idOf(one.After)] = true
		}
		if err := settle(); err != nil {
			return nil, err
		}
	}
	if len(done) > 0 && scope.outPlan != nil {
		*scope.outPlan = nil
	}
	return done, nil
}

// standing reads how the due dates stood before some changes, once for a scope that is Remembering.
func (b *Book) standing(changes []Change, scope Scope) (*standing, error) {
	out := scope.first
	if out == nil {
		out = &standing{}
	} else if out.before != nil {
		return out, nil
	}
	out.before, out.deleted = b.before(changes, scope), map[string]bool{"": true}
	var err error
	if out.were, err = out.before.paidDues(); err != nil {
		return nil, err
	}
	for _, paid := range out.were {
		if b.Find(paid.entry) < 0 {
			out.deleted[paid.entry] = true
		}
	}
	return out, nil
}

// preferArrivedIncluded lets a lower-ranked escrow share (canonical over -next, or -next over
// -next-2) moved back onto the loan take the place of an unprotected higher-ranked share in the
// same month so the month is not charged twice.
func (b *Book) preferArrivedIncluded(paid []paidDue, taken, arrived map[string]bool) {
	for _, id := range slices.Sorted(maps.Keys(arrived)) {
		if taken[id] {
			continue
		}
		at := b.Find(id)
		if at < 0 {
			continue
		}
		key, ok := b.includedEntry(b.Rows[at])
		if !ok {
			continue
		}
		month, rank := monthOfKey(key), shareRank(key)
		best, bestRank := -1, rank
		for i := range paid {
			if MonthOf(paid[i].by.Date) != month || paid[i].entry == "" {
				continue
			}
			cur := b.Find(paid[i].entry)
			if cur < 0 || Protected(b.Rows[cur]) {
				continue
			}
			if curKey, ok := b.includedEntry(b.Rows[cur]); ok && monthOfKey(curKey) == month {
				if r := shareRank(curKey); r > bestRank {
					best, bestRank = i, r
				}
			}
		}
		if best >= 0 {
			delete(taken, paid[best].entry)
			paid[best].entry, taken[id] = id, true
		}
	}
}

// withEntries is paidDues, where a due date still has the entry that it had, also when its payment moved to another month
// or another due date was completed on the same day. It also returns the entries that belong to a due date.
func (b *Book) withEntries(past map[dueKey]paidDue) (paid []paidDue, taken map[string]bool, err error) {
	if paid, err = b.paidDues(); err != nil {
		return nil, nil, err
	}
	for i := range paid {
		had := past[paid[i].dueKey].entry
		if had == "" || had == paid[i].entry {
			continue
		}
		if j := slices.IndexFunc(paid, func(p paidDue) bool { return p.entry == had }); j >= 0 && past[paid[j].dueKey].entry != had && sameDay(paid[i].by, paid[j].by) {
			paid[i].entry, paid[j].entry = had, paid[i].entry
		}
	}
	taken = map[string]bool{}
	for _, p := range paid {
		taken[p.entry] = true
	}
	for i := range paid {
		if entry := past[paid[i].dueKey].entry; paid[i].entry == "" && entry != "" && !taken[entry] && b.Find(entry) >= 0 {
			paid[i].entry, taken[entry] = entry, true
		}
	}
	return paid, taken, nil
}

// lowerParts notes the payments that were parts of one, or only enough to pay the loan off, or came on the day of the
// one that completed a due date, or completed none before with an entry on their day: none of them was ever a regular one,
// and the entry of that day is not theirs.
func (b *Book) lowerParts(before *Book, were []paidDue) {
	completed := func(row domain.Transaction) bool {
		return slices.ContainsFunc(were, func(p paidDue) bool { return p.by.ID == row.ID })
	}
	for _, entry := range before.Rows {
		if _, ok := b.includedEntry(entry); !ok {
			continue
		}
		for i := range before.Rows {
			if row := &before.Rows[i]; sameDay(*row, entry) && before.IsPayment(row) && !completed(*row) {
				b.lower(row.ID)
			}
		}
	}
	for i := range b.Rows {
		if row := &b.Rows[i]; b.IsPayment(row) && slices.ContainsFunc(were, func(p paidDue) bool { return sameDay(p.by, *row) }) &&
			!completed(*row) {
			b.lower(row.ID)
		}
	}
	for _, paid := range were {
		if len(paid.from) > 1 || paid.last {
			for _, part := range paid.from {
				b.lower(part.ID)
			}
		}
	}
}

// restateIncluded brings the entry of a due date up to date with the payment that completed it.
func (b *Book) restateIncluded(paid paidDue, past map[dueKey]paidDue, asked bool) ([]Booked, error) {
	entry := b.Rows[b.Find(paid.entry)]
	if Protected(entry) || b.confirmedAfter(entry) || b.confirmedAfter(paid.by) {
		return nil, nil
	}
	amount := -b.Stated(entry)
	if _, whole := past[paid.dueKey]; asked || amount <= 0 && !whole {
		amount = b.includedOn(paid.due)
	}
	key, _ := b.includedEntry(entry)
	if monthOfKey(key) != MonthOf(paid.by.Date) {
		done := b.dropIncluded(entry.ID)
		booked, err := b.bookIncluded(paid, amount, &entry)
		return append(done, booked...), err
	}
	if amount > 0 && b.chargedIncluded(paid, amount) {
		return b.dropIncluded(entry.ID), nil
	}
	updated, err := txnlinks.WithAmount(entry, b.Stored(-amount))
	if err != nil {
		return nil, err
	}
	updated.Date = paid.by.Date
	if entry.Amount == updated.Amount && entry.Date.Equal(updated.Date) && entry.SplitsReconcile() {
		return nil, nil
	}
	b.Rows[b.Find(entry.ID)] = updated
	return []Booked{{Change: Change{&entry, &updated}}}, nil
}

// bookIncluded books the taxes and insurance of a due date. It books nothing when the lender charged them, or when
// the debt was confirmed later than the payment. was is the entry in another month whose place it takes, or nil.
func (b *Book) bookIncluded(paid paidDue, amount int64, was *domain.Transaction) ([]Booked, error) {
	if amount <= 0 || b.confirmedAfter(paid.by) || b.chargedIncluded(paid, amount) {
		return nil, nil
	}
	entry := domain.Transaction{AccountID: b.Account.ID, Date: paid.by.Date, Amount: b.Stored(-amount)}
	if was != nil {
		carryShareMeta(&entry, *was)
		if entry.HasSplits() {
			var err error
			if entry, err = txnlinks.WithAmount(entry, entry.Amount); err != nil {
				return nil, err
			}
		}
	}
	entry.ID = b.FreeShareID(IncludedPrefix, MonthOf(paid.by.Date))
	b.Rows = append(b.Rows, entry)
	return []Booked{{Change: Change{After: &entry}, Payment: &paid.by}}, nil
}

// dropIncluded takes an entry back, unless it is protected.
func (b *Book) dropIncluded(id string) []Booked {
	i := b.Find(id)
	if i < 0 || Protected(b.Rows[i]) {
		return nil
	}
	entry := b.Rows[i]
	b.Rows = slices.Delete(slices.Clone(b.Rows), i, i+1)
	return []Booked{{Change: Change{Before: &entry}}}
}

// dropLeft takes back the entries that belong to no due date, in months without a payment or with the charge of the
// lender.
func (b *Book) dropLeft(months, taken map[string]bool) []Booked {
	var done []Booked
	for _, row := range slices.Clone(b.Rows) {
		key, ok := b.includedEntry(row)
		if month := monthOfKey(key); ok && !taken[row.ID] && months[month] && (!b.paysIn(month, nil) || b.Charged(row.Date, b.Stated(row))) {
			done = append(done, b.dropIncluded(row.ID)...)
		}
	}
	return done
}

// chargedIncluded reports whether the lender charged the taxes and insurance of a due date: in the month of its
// payment, and for a second one there in the month in which it was due, or next to those of the first one.
func (b *Book) chargedIncluded(paid paidDue, part int64) bool {
	if paid.nth == 0 {
		return b.Charged(paid.by.Date, -part)
	}
	if MonthOf(paid.due) != MonthOf(paid.by.Date) && b.Charged(paid.due, -part) {
		return true
	}
	charges := 0
	for _, row := range b.Rows {
		only := Book{Account: b.Account, Rows: []domain.Transaction{row}, convention: b.convention}
		if only.Charged(paid.by.Date, -part) {
			charges++
		}
	}
	return charges > paid.nth
}

// RepairIncluded books what is missing for the due dates that a merge touched, by the months of their payments,
// and takes back what is left in a month without a payment. Two devices can each have a part of one payment, or
// each the first payment of a month. sides are the entries that each had: what was booked there for a due date that
// is not paid any more is taken back, as when one device removed a part and the other one added the last. What was
// left out is not booked, see LeavesOut.
func (b *Book) RepairIncluded(months map[string]bool, sides ...[]domain.Transaction) ([]Booked, error) {
	had := map[string]bool{}
	for _, rows := range sides {
		side := b.with(rows)
		were, err := side.paidDues()
		if err != nil {
			return nil, err
		}
		b.lowerParts(side, were)
		for _, paid := range were {
			had[paid.entry] = true
		}
	}
	paid, err := b.paidDues()
	if err != nil {
		return nil, err
	}
	taken := map[string]bool{}
	for _, p := range paid {
		taken[p.entry] = true
	}
	done := b.dropLeft(months, taken)
	for _, row := range slices.Clone(b.Rows) {
		if key, ok := b.includedEntry(row); ok && had[row.ID] && !taken[row.ID] && months[monthOfKey(key)] {
			done = append(done, b.dropIncluded(row.ID)...)
		}
	}
	for i := 0; i < len(paid); i++ {
		p := paid[i]
		if p.entry != "" || b.left.included[p.dueKey] || !slices.ContainsFunc(p.from, func(row domain.Transaction) bool { return months[MonthOf(row.Date)] }) {
			continue
		}
		booked, err := b.bookIncluded(p, b.includedOn(p.due), nil)
		if err != nil {
			return nil, err
		}
		if done = append(done, booked...); len(booked) == 0 {
			continue
		}
		if paid, err = b.paidDues(); err != nil {
			return nil, err
		}
	}
	return done, nil
}

// LostIncluded reports whether changes take away the taxes and insurance of a due date that is paid all the same.
// Whoever booked them did not know of the payment that is left, or its own entry would be there. A due date that the app
// books by itself, and leaves to the household because this very Undo takes its booking back, counts as before: a payment
// by hand was not for it, so nothing is missing. knownBefore, when non-nil, reports whether a payment ID was already
// entered locally before the undone command (not synced in after it): a due date that already had no entry before Undo
// and whose payments were all known locally did not lose its entry.
func (b *Book) LostIncluded(changes []Change, scope Scope, knownBefore func(string) bool) (bool, error) {
	were, err := b.before(changes, scope).paidDues()
	if err != nil {
		return false, err
	}
	gone, goneMonth, without := map[dueKey]bool{}, map[string]bool{}, map[dueKey]string{}
	for _, paid := range were {
		if paid.entry == "" {
			without[paid.dueKey] = paid.by.ID
			continue
		}
		if b.Find(paid.entry) < 0 {
			gone[paid.dueKey] = true
			if b.Find(paid.by.ID) < 0 {
				goneMonth[MonthOf(paid.by.Date)] = true
			}
		}
	}
	if len(gone) == 0 {
		return false, nil
	}
	try := *b
	try.Rows = slices.Clone(b.Rows)
	if b.home != nil && scope.Was != nil && scope.Was.home != nil {
		then := b.home.stillBooking(*scope.Was.home)
		try.home = &then
	}
	are, err := try.paidDues()
	if err != nil {
		return false, err
	}
	allKnown := func(rows []domain.Transaction) bool {
		if knownBefore == nil {
			return false
		}
		for _, row := range rows {
			if !knownBefore(row.ID) {
				return false
			}
		}
		return true
	}
	for _, paid := range are {
		if paid.entry != "" {
			continue
		}
		if !gone[paid.dueKey] && (!goneMonth[MonthOf(paid.by.Date)] || without[paid.dueKey] == paid.by.ID && allKnown(paid.from)) {
			continue
		}
		if booked, err := try.bookIncluded(paid, b.includedOn(paid.due), nil); err != nil || len(booked) > 0 {
			return true, err
		}
	}
	return false, nil
}

// WithStillBooking returns a copy of b whose bills still treat any autopost due date taken back by
// this Undo as booked by itself (matching scope.Was), so exact-Undo checks do not mistake a taken-back
// autopost for a synced payment.
func (b *Book) WithStillBooking(was *Book) *Book {
	out := *b
	out.Rows = slices.Clone(b.Rows)
	if b.home != nil && was != nil && was.home != nil {
		then := b.home.stillBooking(*was.home)
		out.home = &then
	}
	return &out
}

// WithNothingTakenBack returns a copy of b whose bills book every due date by themselves again of which somebody took the
// booking back: as they were before that.
func (b *Book) WithNothingTakenBack() *Book {
	out := *b
	out.Rows = slices.Clone(b.Rows)
	if b.home != nil {
		then := b.home.Remembering()
		then.TakenBack = nil
		out.home = &then
	}
	return &out
}

// before is Before with the bills of then: a booking marks a due date and moves the bill on, and an Undo of it takes both back.
func (b *Book) before(changes []Change, scope Scope) *Book {
	out := b.Before(changes)
	if scope.Was != nil {
		out.home = scope.Was.home
	}
	return out
}

// Before is the book as it was before some changes to its entries.
func (b *Book) Before(changes []Change) *Book {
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
