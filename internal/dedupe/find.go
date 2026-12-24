// SPDX-License-Identifier: MIT

package dedupe

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/transferpair"
)

// Near is the most days there can be between two entries for one payment. Banks book a card payment up
// to three working days after it was made, and a weekend can lie between.
const Near = 5

// Books is what Find looks at.
type Books struct {
	Transactions []domain.Transaction
	Accounts     []domain.Account
	Links        []domain.TxnLink
	// Recurring are the bills. Without them, an entry that a bill added is never likely to be the one of
	// a file on another day.
	Recurring []domain.Recurring
	// Name returns what the household calls a payee. Without it every payee is called as it is.
	Name  func(payee string) string
	Rates currency.Rates
	// Apart reports whether a person said that two entries are different payments. The ids are those
	// of Entry.ID. Without it nobody did.
	Apart func(a, b string) (bool, error)
	// ApartNames reports the same of two names, as Copies.Names has them. Without it nobody did.
	ApartNames func(a, b string) (bool, error)
}

// Entry is one transaction, or a transfer with both its sides.
type Entry struct {
	// From is the transaction, or the side of a transfer where the money left.
	From domain.Transaction
	// To is the other side of a transfer, or nil.
	To *domain.Transaction
}

// ID is the id of From.
func (e Entry) ID() string { return e.From.ID }

// Rows are the transactions of an entry, one or two.
func (e Entry) Rows() []domain.Transaction {
	if e.To == nil {
		return []domain.Transaction{e.From}
	}
	return []domain.Transaction{e.From, *e.To}
}

// Has reports whether a transaction is one side of the entry.
func (e Entry) Has(transactionID string) bool {
	return e.From.ID == transactionID || e.To != nil && e.To.ID == transactionID
}

// Copies are entries that may be the same payment.
type Copies struct {
	// Entries come by day. On one day those that did not come from a file are first, then they are in
	// the order of their ids.
	Entries []Entry
	Reason  Reason
	// Likely means that they are probably one payment, otherwise all of them may be real.
	Likely bool
	// Apart means that a person said that they are different payments. They are no question any more.
	Apart bool
	// Names are what the two entries of a group with BillDays are called, when that differs, in the
	// order of the alphabet. A person who says that they are two payments says it of the names.
	Names []string
	// Statement is the day of the statement that all of them were matched with, or zero.
	Statement time.Time
}

// Has reports whether a transaction is in the group.
func (c Copies) Has(transactionID string) bool {
	return slices.ContainsFunc(c.Entries, func(e Entry) bool { return e.Has(transactionID) })
}

// Find returns the groups of entries that may be the same payment, the newest first. It is the one
// answer for every page that mentions them.
//
// Entries belong together by the first of these rules that fits, and are in one group at most:
//
//   - The same account, day, amount and payee, as Key compares them.
//   - An entry from a file and one that is not, with the same account, amount and payee, up to Near days
//     apart: a payment that was written down when it was made and booked by the bank later.
//   - An entry that a bill added and one from a file, with the same account and amount, up to Near days
//     apart, whatever their payees.
//   - Two transfers between the same accounts with the same amounts, up to Near days apart.
//   - A transfer and an entry from a file with the account and amount of one of its sides, up to Near
//     days apart.
//
// Where entries are compared across days, each goes with the nearest one, and two that both came from
// files are left alone: a bank lists each payment once. An entry of which nobody noted how it was made is
// only compared on its day. Balance corrections are never looked at. What was kept apart gives way to
// what is still open, so that a new entry is compared with the old ones as well.
//
// A group on one day is likely when its entries came in two ways. One on two days is likely only when a
// bill explains it, as ofOneBill says.
//
// The result does not depend on the order of the transactions.
func Find(b Books) ([]Copies, error) {
	f := newFinder(b)
	same := f.sameDay()
	apart := make([]bool, len(same))
	for i, group := range same {
		var err error
		if apart[i], err = f.allApart(group); err != nil {
			return nil, err
		}
		if !apart[i] {
			f.take(group, "", false)
		}
	}
	rules := [][]pair{f.payeeDays(), f.billDays(), f.transfers(), f.transferAndFile()}
	if err := f.takePairs(rules, false); err != nil {
		return nil, err
	}
	for i, group := range same {
		if apart[i] && f.free(group) {
			f.take(group, "", true)
		}
	}
	if err := f.takePairs(rules, true); err != nil {
		return nil, err
	}
	slices.SortFunc(f.found, func(x, y Copies) int {
		a, b := x.Entries[0], y.Entries[0]
		return cmp.Or(dayOf(b.From).Compare(dayOf(a.From)), cmp.Compare(a.ID(), b.ID()))
	})
	return f.found, nil
}

// finder holds the entries by their index. All lists of indexes are in the order of the entries.
type finder struct {
	Books
	entries  []Entry
	payees   []string // of From
	accounts map[string]domain.Account
	items    map[string]domain.Recurring
	bills    map[string]paid // by transaction
	claimed  []bool
	found    []Copies
}

func newFinder(b Books) *finder {
	f := &finder{Books: b, accounts: make(map[string]domain.Account, len(b.Accounts)), bills: map[string]paid{}, items: map[string]domain.Recurring{}}
	for _, account := range b.Accounts {
		f.accounts[account.ID] = account
	}
	for _, item := range b.Recurring {
		f.items[item.ID] = item
	}
	for _, link := range b.Links {
		if item, due, ok := link.OccurrenceRef(); ok {
			for _, id := range link.TxnIDs {
				f.bills[id] = paid{item, dateutil.CalendarDayUTC(due)}
			}
		}
	}
	f.enter()
	rank := func(e Entry) int {
		if FromFile(e.From) {
			return 1
		}
		return 0
	}
	slices.SortFunc(f.entries, func(a, b Entry) int {
		return cmp.Or(dayOf(a.From).Compare(dayOf(b.From)), rank(a)-rank(b), cmp.Compare(a.ID(), b.ID()))
	})
	f.claimed = make([]bool, len(f.entries))
	f.payees = make([]string, len(f.entries))
	for i, e := range f.entries {
		f.payees[i] = payeeOf(e.From)
	}
	return f
}

// enter makes the entries. A transaction that is alone with its account and amount cannot be a copy, so
// most of a ledger is left out at once.
func (f *finder) enter() {
	count := make(map[alike]int, len(f.Transactions))
	var moves []domain.Transaction
	for i := range f.Transactions {
		t := &f.Transactions[i]
		count[alikeOf(t)]++
		if t.IsTransfer() {
			moves = append(moves, *t)
		}
	}
	var paired map[string]bool
	var pairs []transferpair.Pair
	if len(moves) > 0 {
		pairs = transferpair.NewSides(moves, f.Rates, f.Books.Accounts...).Pairs()
		paired = make(map[string]bool, len(pairs)*2)
		for i := range pairs {
			paired[pairs[i].From.ID], paired[pairs[i].To.ID] = true, true
		}
	}
	n := 0
	for i := range pairs {
		if count[alikeOf(&pairs[i].From)] > 1 || count[alikeOf(&pairs[i].To)] > 1 {
			n++
		}
	}
	for i := range f.Transactions {
		t := &f.Transactions[i]
		if count[alikeOf(t)] > 1 && !paired[t.ID] && !t.IsBalanceCheckpoint() {
			n++
		}
	}
	f.entries = make([]Entry, 0, n)
	for i := range pairs {
		p := pairs[i]
		if count[alikeOf(&p.From)] > 1 || count[alikeOf(&p.To)] > 1 {
			f.entries = append(f.entries, Entry{From: p.From, To: &p.To})
		}
	}
	for i := range f.Transactions {
		t := &f.Transactions[i]
		if count[alikeOf(t)] > 1 && !paired[t.ID] && !t.IsBalanceCheckpoint() {
			f.entries = append(f.entries, Entry{From: *t})
		}
	}
}

func (f *finder) free(group []int) bool {
	return !slices.ContainsFunc(group, func(i int) bool { return f.claimed[i] })
}

// allApart reports whether every two entries of a group were kept apart.
func (f *finder) allApart(group []int) (bool, error) {
	if f.Apart == nil {
		return false, nil
	}
	for i, a := range group {
		for _, b := range group[i+1:] {
			if apart, err := f.Apart(f.entries[a].ID(), f.entries[b].ID()); err != nil || !apart {
				return false, err
			}
		}
	}
	return true, nil
}

// names returns what a bill's entry and one of a file are called, when that differs.
func (f *finder) names(p pair) []string {
	a, b := f.called(p.a), f.called(p.b)
	if p.reason != BillDays || a == b || a == "" || b == "" {
		return nil
	}
	return []string{min(a, b), max(a, b)}
}

func (f *finder) namesApart(p pair) (bool, error) {
	names := f.names(p)
	if f.ApartNames == nil || names == nil {
		return false, nil
	}
	return f.ApartNames(names[0], names[1])
}

// called is the payee of an entry as the household calls it, or its text, written as Key writes it.
func (f *finder) called(entry int) string {
	if f.Name == nil {
		return f.payees[entry]
	}
	t := f.entries[entry].From
	return payeeOf(domain.Transaction{Desc: f.Name(cmp.Or(t.Payee, t.Desc))})
}

// takePairs takes the pairs whose entries are free, those that were kept apart or those that were not.
func (f *finder) takePairs(rules [][]pair, apart bool) error {
	for _, pairs := range rules {
		for _, p := range pairs {
			group := []int{p.a, p.b}
			if !f.free(group) {
				continue
			}
			is, err := f.allApart(group)
			if err == nil && !is {
				is, err = f.namesApart(p)
			}
			if err != nil {
				return err
			}
			if is == apart {
				f.take(group, p.reason, apart)
				f.found[len(f.found)-1].Names = f.names(p)
			}
		}
	}
	return nil
}

// take makes a group. Without a reason its entries look the same, and how they came there says why.
func (f *finder) take(group []int, reason Reason, apart bool) {
	out := Copies{Reason: reason, Apart: apart}
	for _, i := range group {
		f.claimed[i] = true
		out.Entries = append(out.Entries, f.entries[i])
	}
	out.Statement = f.statement(out.Entries)
	switch {
	case !out.Statement.IsZero():
		out.Reason = Matched
	case f.ownBills(out.Entries):
		out.Reason = Bills
	case reason == "":
		out.Reason, out.Likely = came(out.Entries)
	case reason == BillDays:
		out.Likely = f.ofOneBill(group)
	}
	f.found = append(f.found, out)
}

// withPayee returns what an entry has in common with others of its payee.
func (f *finder) withPayee(entry int) alike {
	key := alikeOf(&f.entries[entry].From)
	key.payee = f.payees[entry]
	return key
}

// sameDay returns the entries with the same Key.
func (f *finder) sameDay() [][]int {
	type sameDay struct {
		alike
		day int64
	}
	byKey := map[sameDay][]int{}
	var keys []sameDay
	for i, e := range f.entries {
		if e.To != nil {
			continue
		}
		key := sameDay{f.withPayee(i), dayOf(e.From).Unix()}
		if byKey[key] = append(byKey[key], i); len(byKey[key]) == 2 {
			keys = append(keys, key)
		}
	}
	out := make([][]int, len(keys))
	for i, key := range keys {
		out[i] = byKey[key]
	}
	return out
}
