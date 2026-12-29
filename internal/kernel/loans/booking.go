// SPDX-License-Identifier: MIT

package loans

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/debtsign"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// What the household is told about the part of a payment that does not lower a loan. The arguments are
// the name of the loan and the amount.
const (
	NoticeInterest = "loans.notice.interest"
	NoticeIncluded = "loans.notice.included"
)

// share is a part of a loan payment that does not lower the debt. It is booked on the loan next to
// the payment, once a month.
type share struct {
	repay.Part
	desc, notice string
}

var (
	interestShare = share{Part: repay.InterestPart, desc: "Interest, estimated", notice: NoticeInterest}
	includedShare = share{Part: repay.IncludedPart, desc: "Taxes and insurance, estimated", notice: NoticeIncluded}
)

// book is one loan while a command changes its payments or terms.
type book struct{ *repay.Book }

// bookShares keeps the interest, and what else a payment contains, next to the payments of loans
// (#561). Payments that were saved before this was so are left alone. The rules are those of
// repay.Book.Follow, which previews of a payment go by as well.
func bookShares(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	acctDeltas, err := kernel.Deltas(tx, kernel.Accounts)
	if err != nil {
		return err
	}
	touched := map[string][]repay.Change{}
	for _, d := range deltas {
		ids := map[string]bool{}
		for _, row := range []*domain.Transaction{d.Before, d.After} {
			if row != nil && !ids[row.AccountID] {
				ids[row.AccountID] = true
				touched[row.AccountID] = append(touched[row.AccountID], repay.Change{Before: d.Before, After: d.After})
			}
		}
	}
	scopes, priors := map[string]repay.Scope{}, map[string]domain.Account{}
	for _, d := range acctDeltas {
		if d.Before != nil {
			priors[d.Before.ID] = *d.Before
		}
		if d.After != nil && d.After.IsInstallment() {
			if all, from, ok := repay.TermsScope(d.Before, *d.After); ok {
				scopes[d.After.ID] = repay.Scope{All: all, From: from}
				if _, seen := touched[d.After.ID]; !seen {
					touched[d.After.ID] = nil
				}
			}
		}
	}
	if err := touchBillLoans(tx, touched); err != nil {
		return err
	}
	if len(touched) == 0 {
		return nil
	}
	for _, id := range slices.Sorted(maps.Keys(touched)) {
		account, found, err := kernel.Get(tx, kernel.Accounts, id)
		if err != nil {
			return err
		}
		if !found || !account.IsInstallment() {
			continue
		}
		all, err := kernel.List(tx, kernel.Transactions)
		if err != nil {
			return err
		}
		b, scope := book{repay.NewBook(account, all, tx.Now())}, scopes[id]
		if err := b.askedBy(tx); err != nil {
			return err
		}
		prior, changed := priors[id]
		if !changed {
			prior = account
		}
		home, err := kernelread.PayableFor(tx.Before(), prior, tx.Now())
		if err != nil {
			return err
		}
		scope.Was = repay.NewBook(prior, b.Before(touched[id]).Rows, tx.Now()).AskedBy(home)
		if tx.Undoing() {
			err = b.mend(tx, touched[id], scope, changed)
		} else {
			err = b.update(tx, touched[id], scope)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// touchBillLoans adds installment loans whose payment-to-due-date assignment can shift when a bill
// is marked paid, skipped, or edited.
func touchBillLoans(tx *kernel.Tx, touched map[string][]repay.Change) error {
	beforePaid, _, err := kernel.Value(tx.Before(), kernel.Values, bills.PaidKey)
	if err != nil {
		return err
	}
	afterPaid, _, err := kernel.Value(tx, kernel.Values, bills.PaidKey)
	if err != nil {
		return err
	}
	paidChanged := beforePaid != afterPaid
	recDeltas, err := kernel.Deltas(tx, kernel.Recurring)
	if err != nil {
		return err
	}
	if !paidChanged && len(recDeltas) == 0 {
		return nil
	}
	accts, err := kernel.List(tx, kernel.Accounts)
	if err != nil {
		return err
	}
	for _, a := range accts {
		if !a.IsInstallment() || a.DueDayOfMonth <= 0 {
			continue
		}
		if _, seen := touched[a.ID]; seen {
			continue
		}
		if paidChanged || slices.ContainsFunc(recDeltas, func(d kernel.Delta[domain.Recurring]) bool {
			for _, item := range []*domain.Recurring{d.Before, d.After} {
				if item != nil && (item.PaysAccountID == a.ID || item.PaysAccountID == "" && item.Amount.IsNegative()) {
					return true
				}
			}
			return false
		}) {
			touched[a.ID] = nil
		}
	}
	return nil
}

// askedBy tells the book which bills ask for the payments, when it matters: taxes and insurance are booked for the due date
// that a payment is for.
func (b book) askedBy(tx *kernel.Tx) error {
	home, err := kernelread.PayableFor(tx, b.Account, tx.Now())
	b.AskedBy(home)
	return err
}

// mend brings the shares up to date after an Undo of an older change. What it takes back or puts back comes with
// the shares of then: where one is missing it is booked, where nothing is paid it goes, and the interest of what
// came later is worked out anew. An Undo right after a change is exact and needs none of it, unless what another
// device did came in between. One that only takes back what was worked out itself, with the payments and the terms
// (retermed) as they are, is always exact: the estimates of before are money that somebody has seen.
func (b book) mend(tx *kernel.Tx, changes []repay.Change, scope repay.Scope, retermed bool) error {
	if exact, err := tx.Exact(kernel.RefOf(kernel.Accounts, b.Account.ID), kernel.Transactions.Table()); err != nil {
		return err
	} else if exact {
		if !retermed && !b.paid(changes) {
			return nil
		}
		if joined, err := b.joined(tx, changes, scope); err != nil || !joined {
			return err
		}
	}
	m, err := b.back(tx, changes)
	if err != nil {
		return err
	}
	scope = scope.Remembering()
	if err := b.mendIncluded(tx, m, scope); err != nil {
		return err
	}
	var repaired []repay.Booked
	for _, month := range slices.Sorted(maps.Keys(m.months)) {
		done, err := b.RepairInterest(month)
		if err != nil {
			return err
		}
		if _, err := b.write(tx, interestShare, done, map[string]bool{}); err != nil {
			return err
		}
		repaired = append(repaired, done...)
	}
	if scope.From == "" || m.from != "" && m.from < scope.From {
		scope.From = m.from
	}
	done, err := b.Follow(repay.InterestPart, nil, scope)
	if err != nil {
		return err
	}
	done = b.withoutNothing(done)
	if _, err = b.write(tx, interestShare, done, map[string]bool{}); err != nil {
		return err
	}
	return b.Again(m.payments, scope, append(repaired, done...), b.saving(tx, map[repay.Part]int64{}))
}

// withoutNothing takes an entry back that an Undo would leave with an amount of zero: without the undone change it
// would never have been booked. A form leaves such an entry, because somebody can give the loan its rate again there.
func (b book) withoutNothing(done []repay.Booked) []repay.Booked {
	for i, d := range done {
		if d.Before != nil && d.After != nil && !d.Before.Amount.IsZero() && d.After.Amount.IsZero() && !repay.Protected(*d.Before) {
			done[i].After = nil
			b.Rows = slices.DeleteFunc(b.Rows, func(row domain.Transaction) bool { return row.ID == d.Before.ID })
		}
	}
	return done
}

// joined reports whether an Undo that takes back the latest change still does not find what was there before it: a
// payment that another device had entered earlier came with a sync after it. No time tells that, because each device
// writes down its own. What is booked does: when interest, taxes or insurance go and leave a payment behind that
// they belong to, they were booked without knowing of it, and when interest comes back and is not what this app
// works out now, there is a payment that it did not count. Interest that is not in the history is from an earlier
// version, and stays as it was.
func (b book) joined(tx *kernel.Tx, changes []repay.Change, scope repay.Scope) (bool, error) {
	entries, err := kernel.List(tx, kernel.History)
	if err != nil {
		return false, err
	}
	// An earlier Undo of a booking left the interest and the taxes as they were, although the payments are for other due
	// dates since. So an entry that is right by the bills of before that Undo says nothing of another payment either. Some
	// can be from before it and some from after it, so each one is asked about by itself.
	now, err := b.uncounted(entries, changes, scope)
	if err != nil || !now.missing && len(now.odd) == 0 {
		return false, err
	}
	then, err := book{b.WithNothingTakenBack()}.uncounted(entries, changes, scope)
	if err != nil {
		return false, err
	}
	return now.missing && then.missing || slices.ContainsFunc(now.odd, func(id string) bool { return slices.Contains(then.odd, id) }), nil
}

// uncounted is what the entries of a loan say about a payment that they were booked without.
type uncounted struct {
	missing bool     // a payment is left without something that belongs to it
	odd     []string // the interest entries that would have another amount or day now
}

// uncounted is what joined asks, by the bills as the book has them.
func (b book) uncounted(entries []auditlog.Entry, changes []repay.Change, scope repay.Scope) (out uncounted, err error) {
	if b.paid(changes) {
		if out.missing, err = b.leavesBehind(entries, changes, scope); err != nil {
			return out, err
		}
	}
	try := book{b.WithStillBooking(scope.Was)}
	for _, month := range try.PartMonths(repay.InterestPart, "", true) {
		i := try.FindShare(repay.InterestPrefix, month)
		if i < 0 {
			continue
		}
		row := try.Rows[i]
		if known, err := workedOut(entries, row); err != nil {
			return out, err
		} else if !known {
			continue
		}
		if before, _, err := try.Restate(repay.InterestPart, month); err != nil {
			return out, err
		} else if before != nil {
			out.odd = append(out.odd, before.ID)
			try = book{b.WithStillBooking(scope.Was)} // the others are asked about with this one as it is
		}
	}
	return out, nil
}

// leavesBehind reports whether interest, taxes or insurance go with changes and leave a payment behind that they belong to.
func (b book) leavesBehind(entries []auditlog.Entry, changes []repay.Change, scope repay.Scope) (bool, error) {
	try := book{b.WithStillBooking(scope.Was)}
	for _, c := range changes {
		if c.After != nil || !strings.HasPrefix(c.Before.ID, interestShare.Prefix) {
			continue
		}
		if booked, err := try.RepairInterest(b.ShareMonth(*c.Before)); err != nil || len(booked) > 0 {
			return true, err
		}
	}
	added := addedHere(entries)
	return b.LostIncluded(changes, scope, func(id string) bool { return added[id] })
}

// addedHere are the ids of the entries that the commands of a history added.
func addedHere(entries []auditlog.Entry) map[string]bool {
	added := map[string]bool{}
	for _, e := range entries {
		if e.IsUndo() {
			continue
		}
		for _, c := range e.Changes {
			if c.Table == kernel.Transactions.Table() && c.Added() {
				added[c.ID] = true
			}
		}
	}
	return added
}

// paid reports whether a change is to more than the shares.
func (b book) paid(changes []repay.Change) bool {
	return slices.ContainsFunc(changes, func(c repay.Change) bool { return !repay.IsShare(b.Account.ID, cmp.Or(c.After, c.Before).ID) })
}

// workedOut reports whether the history has the command that booked an entry as it is, or gave it its amount.
func workedOut(entries []auditlog.Entry, row domain.Transaction) (bool, error) {
	raw, err := json.Marshal(row)
	if err != nil {
		return false, fmt.Errorf("loans: write entry %s: %w", row.ID, err)
	}
	now := kernel.Describe([]kernel.Change{{Table: kernel.Transactions.Table(), ID: row.ID, After: raw}})
	return len(now) == 1 && slices.ContainsFunc(entries, func(e auditlog.Entry) bool {
		return !e.IsUndo() && slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool {
			return c.Table == now[0].Table && c.ID == row.ID && c.After == now[0].After &&
				(c.Added() || slices.ContainsFunc(c.Fields, func(f auditlog.FieldValues) bool { return f.Key == "amount" }))
		})
	}), nil
}

// mendIncluded gives the taxes and insurance that somebody would have who made the change of an Undo with the
// form: which due dates have an entry depends on what was paid before. What the Undo brings back is in the entry again.
func (b book) mendIncluded(tx *kernel.Tx, m takenBack, scope repay.Scope) error {
	for _, c := range m.taxes {
		if err := b.set(tx, cmp.Or(c.After, c.Before).ID, c.Before); err != nil {
			return err
		}
	}
	if _, err := b.follow(tx, includedShare, m.payments, scope); err != nil {
		return err
	}
	for _, c := range m.taxes {
		if c.After == nil {
			continue
		}
		back := *c.After
		if i := b.Find(back.ID); i >= 0 {
			back.Date = b.Rows[i].Date
		} else if !repay.Protected(back) {
			continue
		}
		if err := b.set(tx, back.ID, &back); err != nil {
			return err
		}
	}
	return nil
}

// set makes an entry what it is given, or takes it away without one.
func (b book) set(tx *kernel.Tx, id string, entry *domain.Transaction) error {
	b.Rows = slices.DeleteFunc(b.Rows, func(row domain.Transaction) bool { return row.ID == id })
	if entry == nil {
		_, err := kernel.Delete(tx, kernel.Transactions, id)
		return err
	}
	b.Rows = append(b.Rows, *entry)
	return kernel.Put(tx, kernel.Transactions, *entry)
}

// takenBack is what an Undo does to one loan.
type takenBack struct {
	payments []repay.Change  // to what is paid or charged, without the shares
	months   map[string]bool // in which the interest may be missing, or left
	taxes    []repay.Change  // to entries of taxes and insurance
	from     string          // the first month that it changes
}

// back sorts what an Undo does to a loan. A payment that comes back to a month which never had a share is one
// from before shares were booked, and gets none, unless its interest came to nothing by the terms of then. A share that goes on its own is one that a person deletes again, and
// one that comes back on its own goes when its payment is gone by then.
func (b book) back(tx *kernel.Tx, changes []repay.Change) (takenBack, error) {
	out := takenBack{months: map[string]bool{}}
	since, err := tx.Since()
	if err != nil {
		return out, err
	}
	ids, err := tx.TakesBack(kernel.Transactions.Table())
	if err != nil {
		return out, err
	}
	share := func(id string) bool { return repay.IsShare(b.Account.ID, id) }
	alone := !slices.ContainsFunc(ids, func(id string) bool { return !share(id) })
	shared := map[string]bool{}
	for _, c := range changes {
		for _, row := range []*domain.Transaction{c.Before, c.After} {
			if row == nil || row.AccountID != b.Account.ID || !repay.AffectsShares(c) {
				continue
			}
			month := b.ShareMonth(*row)
			for _, m := range []string{month, repay.MonthOf(row.Date)} {
				if out.from == "" || m < out.from {
					out.from = m
				}
			}
			if _, paid := b.Anchor(month); share(row.ID) && (!alone || c.After != nil && !paid) {
				shared[month], out.months[month] = true, true
			}
		}
		if row := cmp.Or(c.After, c.Before); !alone && share(row.ID) && strings.HasPrefix(row.ID, repay.IncludedPrefix) {
			out.taxes = append(out.taxes, c)
		}
	}
	had := func(month string) bool {
		return shared[month] || slices.ContainsFunc([]string{repay.InterestPrefix, repay.IncludedPrefix}, func(prefix string) bool {
			match := func(id string) bool { return repay.IsShareFor(prefix, b.Account.ID, month, id) }
			return slices.ContainsFunc(ids, match) || since.ChangedFunc(kernel.Transactions.Table(), match)
		})
	}
	free, err := b.freeThen(tx, changes)
	if err != nil {
		return out, err
	}
	maps.Copy(shared, free)
	for _, c := range changes {
		row := cmp.Or(c.After, c.Before)
		if share(row.ID) || !repay.AffectsShares(c) {
			continue
		}
		if c.Before != nil || !b.IsPayment(c.After) || had(b.ShareMonth(*c.After)) || had(repay.MonthOf(c.After.Date)) {
			out.payments = append(out.payments, c)
		}
		for _, row := range []*domain.Transaction{c.Before, c.After} {
			if !b.IsPayment(row) {
				continue
			}
			month := b.ShareMonth(*row)
			if _, paid := b.Anchor(month); !paid || had(month) || had(repay.MonthOf(row.Date)) {
				out.months[month] = true
			}
		}
	}
	return out, nil
}

// freeThen returns the months of the payments that an Undo brings back which cost no interest by the terms that the loan
// had before the change, as at a rate of zero.
func (b book) freeThen(tx *kernel.Tx, changes []repay.Change) (map[string]bool, error) {
	then, known, err := kernel.Earlier(tx, kernel.Accounts, b.Account.ID)
	if err != nil || !known {
		return nil, err
	}
	out := map[string]bool{}
	for _, c := range changes {
		if c.Before != nil || !b.IsPayment(c.After) {
			continue
		}
		free, err := b.FreeWith(then, c.After.Date)
		if err != nil {
			return nil, err
		}
		if free {
			out[b.ShareMonth(*c.After)] = true
			out[repay.MonthOf(c.After.Date)] = true
		}
	}
	return out, nil
}

// update brings included shares and interest up to date for one loan. Included shares run first so
// interest sees updated escrow entries in earlier months; notices still report interest before escrow.
func (b book) update(tx *kernel.Tx, changes []repay.Change, scope repay.Scope) error {
	totals := map[repay.Part]int64{}
	if err := b.FollowAll(changes, scope, b.saving(tx, totals)); err != nil {
		return err
	}
	for _, s := range []share{interestShare, includedShare} {
		if total := totals[s.Part]; total > 0 {
			tx.Notify(s.notice, b.Account.Name, money.New(total, b.Account.Currency))
		}
	}
	return nil
}

// saving returns what writes down what the book does, and adds what is newly booked to totals.
func (b book) saving(tx *kernel.Tx, totals map[repay.Part]int64) func(repay.Part, []repay.Booked) error {
	made := map[string]bool{}
	return func(part repay.Part, done []repay.Booked) error {
		s := interestShare
		if part == repay.IncludedPart {
			s = includedShare
		}
		total, err := b.write(tx, s, done, made)
		if err == nil {
			totals[part], err = money.Add(totals[part], total)
		}
		return err
	}
}

// follow brings one part of the payments up to date with the changes of a command and returns the
// total newly booked amount for notices.
func (b book) follow(tx *kernel.Tx, s share, changes []repay.Change, scope repay.Scope) (int64, error) {
	done, err := b.Follow(s.Part, changes, scope)
	if err != nil {
		return 0, err
	}
	return b.write(tx, s, done, map[string]bool{})
}

// write saves what the book did to its entries, and returns the total that was newly booked and stays. made has the entries that
// the command booked before, and gets the new ones.
func (b book) write(tx *kernel.Tx, s share, done []repay.Booked, made map[string]bool) (int64, error) {
	total := int64(0)
	for _, d := range done {
		switch {
		case d.After == nil:
			if _, err := kernel.Delete(tx, kernel.Transactions, d.Before.ID); err != nil {
				return 0, err
			}
			total += b.Stated(*d.Before)
		case d.Before != nil:
			if err := kernel.Put(tx, kernel.Transactions, b.keep(debtsign.Mark(*d.After, d.Before, b.Account))); err != nil {
				return 0, err
			}
			if made[d.Before.ID] {
				total += b.Stated(*d.Before) - b.Stated(*d.After)
			}
		default:
			entry := *d.After
			if entry.Desc == "" {
				entry.Desc = s.desc
			}
			if len(entry.MemberIDs) == 0 && entry.MemberID == "" {
				entry.MemberIDs = slices.Clone(d.Payment.MemberIDs)
			}
			if !entry.HasSplits() && entry.CategoryID == "" {
				entry.CategoryID = b.category(s)
			}
			if err := kernel.Create(tx, kernel.Transactions, b.keep(debtsign.Mark(entry, nil, b.Account))); err != nil {
				return 0, err
			}
			var err error
			if total, err = money.Add(total, -b.Stated(entry)); err != nil {
				return 0, err
			}
			made[entry.ID] = true
		}
	}
	return total, nil
}

// keep puts an entry as it is saved in the place of the one the book has, and returns it.
func (b book) keep(entry domain.Transaction) domain.Transaction {
	if i := b.Find(entry.ID); i >= 0 {
		b.Rows[i] = entry
	}
	return entry
}

// category is the one the household gave the latest of these entries that has one. An entry that was turned
// into money coming in says nothing about what is charged.
func (b book) category(s share) string { return b.ShareCategory(s.Prefix) }
