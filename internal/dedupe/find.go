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
	// Twice are pairs of transactions that two files booked for one line of the bank, as
	// importtrail.Twice returns them.
	Twice [][2]string
	// Elsewhere reports whether only a file of another account has a transaction: the other side of a
	// transfer, on the day of that file. Without it every one is on a file of its own account.
	Elsewhere func(domain.Transaction) (bool, error)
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
	// Names are what the two entries of a group with BillDays, BillTyped or OtherName are called, when that differs, in the
	// order of the alphabet. A person who says that they are two payments says it of the names.
	Names []string
	// Statement is the day of the statement that all of them were matched with, or zero.
	Statement time.Time
	// OneLine are two of three or more that files booked for one line of the bank, or nil.
	OneLine []string
}

// Has reports whether a transaction is in the group.
func (c Copies) Has(transactionID string) bool {
	return slices.ContainsFunc(c.Entries, func(e Entry) bool { return e.Has(transactionID) })
}

// Suggested are the entries to merge when nobody chose any. Of three or more, one of each origin: a file
// does not list a payment twice, so further ones from it are probably payments of their own. Which of those
// belongs to the one of another file is known when both are for one line of the bank.
func (c Copies) Suggested() []Entry {
	if len(c.Entries) < 3 {
		return c.Entries
	}
	seen := map[string]bool{}
	var out []Entry
	for _, e := range c.Entries {
		origin := cmp.Or(e.From.SourceDocID, "by "+string(e.From.Source))
		if !seen[origin] {
			seen[origin] = true
			out = append(out, e)
		}
	}
	switch {
	case len(out) < 2:
		return c.Entries
	case len(out) < len(c.Entries) && c.OneLine != nil:
		return slices.DeleteFunc(slices.Clone(c.Entries), func(e Entry) bool { return !slices.Contains(c.OneLine, e.ID()) })
	}
	return out
}

// Find returns the groups of entries that may be the same payment, the newest first. It is the one
// answer for every page that mentions them.
//
// Entries belong together by the first of these rules that fits, and are in one group at most:
//
//   - The same account, day, amount and payee, as Key compares them.
//   - Two that files booked for one line of the bank, with the same account and amount, whatever they are
//     called and however far apart they are now: before the lines of files were compared, a payment that
//     was moved to another day was booked again by a file of another format.
//   - An entry from a file and one that is not, with the same account, amount and payee, up to Near days
//     apart: a payment that was written down when it was made and booked by the bank later.
//   - An entry that a bill added and one from a file, with the same account and amount, up to Near days
//     apart, whatever their payees.
//   - An entry that somebody wrote down, and one from a file or one that a bill added, with the same account and
//     amount, up to Near days apart, whatever their payees. These come last.
//   - Two transfers between the same accounts with the same amounts, up to Near days apart.
//   - A transfer and an entry from a file with the account and amount of one of its sides, up to Near
//     days apart.
//
// Where entries are compared across days, each goes with the nearest one, and two others that both came
// from files of one account are left alone: a bank lists each payment once. The other side of a transfer
// is not on such a file when only the file of the first account was read. An entry of which nobody noted
// how it was made is only compared on its day. Balance corrections are never looked at. What was kept apart gives way to
// what is still open, so that a new entry is compared with the old ones as well.
//
// A group on one day is likely when its entries came in two ways, and one that files booked twice always.
// Another one on two days is likely only when a bill explains it, as ofOneBill says.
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
	transfers, err := f.transfers()
	if err != nil {
		return nil, err
	}
	transferAndFile, err := f.transferAndFile()
	if err != nil {
		return nil, err
	}
	rules := [][]pair{f.twice(), f.payeeDays(), f.billDays(), transfers, transferAndFile, f.otherNames()}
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
	days     []time.Time // of From
	payees   []string    // of From
	accounts map[string]domain.Account
	items    map[string]domain.Recurring
	bills    map[string]paid // by transaction
	claimed  []bool
	found    []Copies
}

func newFinder(b Books) *finder {
	f := &finder{Books: b, accounts: make(map[string]domain.Account, len(b.Accounts)), bills: map[string]paid{}, items: make(map[string]domain.Recurring, len(b.Recurring))}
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
	type sortKey struct {
		idx  int
		day  time.Time
		rank int
		id   string
	}
	keys := make([]sortKey, len(f.entries))
	for i := range f.entries {
		r := 0
		if FromFile(f.entries[i].From) {
			r = 1
		}
		keys[i] = sortKey{idx: i, day: dayOf(f.entries[i].From), rank: r, id: f.entries[i].ID()}
	}
	slices.SortFunc(keys, func(a, b sortKey) int {
		return cmp.Or(a.day.Compare(b.day), a.rank-b.rank, cmp.Compare(a.id, b.id))
	})
	sorted := make([]Entry, len(f.entries))
	f.days = make([]time.Time, len(f.entries))
	f.payees = make([]string, len(f.entries))
	for i, k := range keys {
		sorted[i] = f.entries[k.idx]
		f.days[i] = k.day
		f.payees[i] = payeeOf(sorted[i].From)
	}
	f.entries = sorted
	f.claimed = make([]bool, len(f.entries))
	return f
}

// enter makes the entries. A transaction with no other transaction of the same account, currency,
// and amount within Near days cannot match any duplicate rule and is left out at once.
func (f *finder) enter() {
	n := len(f.Transactions)
	if n == 0 {
		return
	}
	type dayIdx struct {
		day int64
		idx int
	}
	// Intrusive per-bucket linked lists avoid allocating a slice for every unique transaction.
	first := make(map[alike]int, n) // stores idx+1; 0 means empty
	next := make([]int, n)          // stores next idx+1; 0 means end
	days := make([]int64, n)
	var moves []int // the transfers
	var idxByID map[string]int
	for i := range n {
		t := &f.Transactions[i]
		if t.IsBalanceCheckpoint() {
			continue
		}
		key := alikeOf(t)
		days[i] = dayOf(*t).Unix() / 86400
		next[i] = first[key]
		first[key] = i + 1
		if t.IsTransfer() {
			if idxByID == nil {
				idxByID = make(map[string]int, 64)
			}
			idxByID[t.ID] = i
			moves = append(moves, i)
		}
	}
	keep, kept := make([]bool, n), 0
	var bucket []dayIdx
	for _, head := range first {
		if next[head-1] == 0 {
			continue
		}
		bucket = bucket[:0]
		for p := head; p != 0; p = next[p-1] {
			idx := p - 1
			bucket = append(bucket, dayIdx{day: days[idx], idx: idx})
		}
		slices.SortFunc(bucket, func(a, b dayIdx) int { return cmp.Compare(a.day, b.day) })
		for j := range bucket {
			if (j > 0 && bucket[j].day-bucket[j-1].day <= Near) || (j+1 < len(bucket) && bucket[j+1].day-bucket[j].day <= Near) {
				keep[bucket[j].idx] = true
				kept++
			}
		}
	}
	kept += f.keepTwice(keep)
	f.entries = make([]Entry, 0, kept)
	var paired []bool
	if len(moves) > 0 {
		paired = make([]bool, n)
		rows := make([]domain.Transaction, len(moves))
		for i, at := range moves {
			rows[i] = f.Transactions[at]
		}
		near := func(id string) bool { return keep[idxByID[id]] }
		pairs := transferpair.NewSides(rows, f.Rates, f.Books.Accounts...).PairsWith(near)
		for i := range pairs {
			p := &pairs[i]
			fi, ti := idxByID[p.From.ID], idxByID[p.To.ID]
			paired[fi], paired[ti] = true, true
			f.entries = append(f.entries, Entry{From: p.From, To: &p.To})
		}
	}
	for i := range n {
		if keep[i] && (paired == nil || !paired[i]) {
			f.entries = append(f.entries, Entry{From: f.Transactions[i]})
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

// names returns what two entries that are compared whatever their names are called, when that differs.
func (f *finder) names(p pair) []string {
	a, b := f.called(p.a), f.called(p.b)
	if p.reason != BillDays && p.reason != BillTyped && p.reason != OtherName || a == b || a == "" || b == "" {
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
	if len(out.Entries) > 2 {
		for _, pair := range f.Twice {
			if out.Has(pair[0]) && out.Has(pair[1]) {
				out.OneLine = pair[:]
				break
			}
		}
	}
	switch {
	case !out.Statement.IsZero():
		out.Reason = Matched
	case f.ownBills(out.Entries):
		out.Reason = Bills
	case reason == "":
		out.Reason, out.Likely = came(out.Entries)
	case reason == TwoFiles:
		out.Likely = true
		if why, sure := came(out.Entries); sure {
			out.Reason = why
		}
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
		key := sameDay{f.withPayee(i), f.days[i].Unix()}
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
