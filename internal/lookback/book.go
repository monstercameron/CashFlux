// SPDX-License-Identifier: MIT

package lookback

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

// Side is money out or money in.
type Side int

// The sides.
const (
	Out Side = iota
	In
)

// Entry is a transaction and what it counts for. Lines holds only the lines that were asked for.
type Entry struct {
	Transaction domain.Transaction
	counted.Entry
}

// Amount returns what an entry adds to the total of its side, in the household's currency. It is
// positive for money out as well.
func (e Entry) Amount() (money.Money, error) { return onSide(e.Kind, e.Value) }

// OwnAmount returns the same in the currency of the transaction.
func (e Entry) OwnAmount() (money.Money, error) { return onSide(e.Kind, e.Own) }

// onSide makes an amount that was spent positive.
func onSide(kind counted.Kind, amount money.Money) (money.Money, error) {
	if kind == counted.Spent {
		return amount.NegChecked()
	}
	return amount, nil
}

// Asked says which transactions a Book is about.
type Asked struct {
	// Account reports whether an account is wanted. Nil means every account.
	Account func(accountID string) bool
	// Line reports whether a line of a transaction is wanted, for example because it belongs to one
	// person. Nil means every line.
	Line func(domain.Transaction, counted.Line) bool
	// From and To, when both are set, limit the returned entries to [From, To] inclusive while
	// still building the refund/link counter over all transactions.
	From, To time.Time
}

// Book holds the transactions that were asked for, oldest first, each with what it counts for.
type Book struct {
	base    string
	today   time.Time
	asked   Asked
	entries []line

	rates       currency.Rates
	refundLinks []domain.TxnLink
	linkedTxns  []domain.Transaction
	linkedIDs   map[string]bool
	refundBack  map[string]money.Money
}

// line is an Entry that points to its transaction. A transaction is large, so putting thousands of them
// into a book of their own would take longer than counting them.
type line struct {
	of *domain.Transaction
	counted.Entry
}

func (l *line) entry() Entry { return Entry{Transaction: *l.of, Entry: l.Entry} }

// on reports whether a line counts on the side of a kind.
func (l *line) on(kind counted.Kind) bool {
	return l.Kind == kind && (!l.Own.IsZero() || !l.Value.IsZero())
}

// New reads all transactions, which must not change while the book is in use. Links and transactions have to be complete: a refund and its purchase
// can lie in different periods and accounts. The error is an amount too large to work with.
func New(all []domain.Transaction, links []domain.TxnLink, rates currency.Rates, today time.Time, asked Asked) (*Book, error) {
	todayDay := dateutil.CalendarDayUTC(today)
	if today.IsZero() {
		todayDay = time.Time{}
	}
	counter := counted.NewAsOf(all, links, rates, todayDay)
	out := &Book{base: rates.Base, today: dateutil.CalendarDayUTC(today), asked: asked, rates: rates}
	out.captureRefunds(all, links, todayDay)
	order := byDay(all, asked)
	out.entries = make([]line, 0, len(order))
	for _, at := range order {
		transaction := &all[at]
		entry, err := counter.Count(*transaction)
		if err != nil {
			return nil, fmt.Errorf("lookback: %w", err)
		}
		if asked.Line != nil {
			part, fits, err := entry.Of(func(line counted.Line) bool { return asked.Line(*transaction, line) })
			if err != nil {
				return nil, fmt.Errorf("lookback: %w", err)
			}
			if !fits {
				continue
			}
			entry = part
		}
		out.entries = append(out.entries, line{of: transaction, Entry: entry})
	}
	return out, nil
}

func (b *Book) captureRefunds(all []domain.Transaction, links []domain.TxnLink, todayDay time.Time) {
	for _, link := range links {
		if link.Kind != domain.TxnLinkRefundPair || len(link.TxnIDs) != 2 {
			continue
		}
		b.refundLinks = append(b.refundLinks, link)
		if b.linkedIDs == nil {
			b.linkedIDs = make(map[string]bool)
		}
		b.linkedIDs[link.TxnIDs[0]], b.linkedIDs[link.TxnIDs[1]] = true, true
	}
	if len(b.refundLinks) == 0 {
		return
	}
	for _, t := range all {
		if b.linkedIDs[t.ID] {
			b.linkedTxns = append(b.linkedTxns, t)
		}
	}
	b.refundBack = txnlinks.NetAdjustmentsAsOf(b.linkedTxns, b.refundLinks, todayDay)
}

// AsOf returns the same transactions as they count on another day.
func (b *Book) AsOf(today time.Time) *Book {
	day := dateutil.CalendarDayUTC(today)
	out := *b
	out.today = day
	if len(b.refundLinks) == 0 {
		return &out
	}
	nextBack := txnlinks.NetAdjustmentsAsOf(b.linkedTxns, b.refundLinks, day)
	if maps.Equal(nextBack, b.refundBack) {
		return &out
	}
	out.refundBack = nextBack
	out.entries = b.recountLinked(day)
	return &out
}

// Through returns the same transactions without those after a day. What each counts for stays as it is
// known today, so money that came back since then still lowers what was spent before.
func (b *Book) Through(day time.Time) *Book {
	out := *b
	out.today = dateutil.CalendarDayUTC(day)
	return &out
}

func (b *Book) recountLinked(day time.Time) []line {
	counter := counted.NewAsOf(b.linkedTxns, b.refundLinks, b.rates, day)
	entries := slices.Clone(b.entries)
	for i := range entries {
		if !b.linkedIDs[entries[i].of.ID] {
			continue
		}
		entry, err := counter.Count(*entries[i].of)
		if err != nil {
			continue
		}
		if b.asked.Line != nil {
			part, fits, err := entry.Of(func(l counted.Line) bool { return b.asked.Line(*entries[i].of, l) })
			if err != nil || !fits {
				continue
			}
			entry = part
		}
		entries[i].Entry = entry
	}
	return entries
}

// Of returns the transactions of b that were asked for, each with what it counted for already. It is
// what New returns for the same question, without counting all of them again. b has to hold every
// transaction, so it must not have been limited itself.
func (b *Book) Of(asked Asked) (*Book, error) {
	out := &Book{
		base: b.base, today: b.today, asked: asked, entries: b.entries,
		rates: b.rates, refundLinks: b.refundLinks, linkedTxns: b.linkedTxns,
		linkedIDs: b.linkedIDs, refundBack: b.refundBack,
	}
	if !asked.From.IsZero() && !asked.To.IsZero() {
		out.entries = b.days(Period{From: dateutil.CalendarDayUTC(asked.From), To: dateutil.CalendarDayUTC(asked.To)})
	}
	if asked.Account == nil && asked.Line == nil {
		return out, nil
	}
	among := out.entries
	out.entries = make([]line, 0, len(among)/4)
	for i := range among {
		entry := &among[i]
		if asked.Account != nil && !asked.Account(entry.of.AccountID) {
			continue
		}
		if asked.Line == nil {
			out.entries = append(out.entries, *entry)
			continue
		}
		part, fits, err := entry.Entry.Of(func(line counted.Line) bool { return asked.Line(*entry.of, line) })
		if err != nil {
			return nil, fmt.Errorf("lookback: %w", err)
		}
		if fits {
			out.entries = append(out.entries, line{of: entry.of, Entry: part})
		}
	}
	return out, nil
}

// byDay returns the places of the transactions of the accounts that were asked for, the oldest day
// first and those of one day as they are. It sorts one number for each, the day before the place,
// because a transaction is large and moving it takes most of the time.
func byDay(all []domain.Transaction, asked Asked) []int {
	const placeBits = 32
	hasRange := !asked.From.IsZero() && !asked.To.IsZero()
	var from, to int64
	capHint := len(all)
	if hasRange {
		from, to = dayNumber(asked.From), dayNumber(asked.To)
		capHint = 0
	}
	keys := make([]int64, 0, capHint)
	for i := range all {
		if asked.Account != nil && !asked.Account(all[i].AccountID) {
			continue
		}
		day := dayNumber(all[i].Date)
		if hasRange && (day < from || day > to) {
			continue
		}
		keys = append(keys, day<<placeBits|int64(i))
	}
	slices.Sort(keys)
	out := make([]int, len(keys))
	for i, key := range keys {
		out[i] = int(key & (1<<placeBits - 1))
	}
	return out
}

// dayNumber numbers the day that t has where it was written down. Two times have the same number when
// dateutil.CalendarDayUTC returns the same day for them, and an earlier day has a lower one.
func dayNumber(t time.Time) int64 {
	const daySeconds = 24 * 60 * 60
	seconds := t.Unix()
	if t.Location() != time.UTC {
		_, offset := t.Zone()
		seconds += int64(offset)
	}
	day := seconds / daySeconds
	if seconds%daySeconds < 0 {
		day--
	}
	return day
}

// First returns the day of the oldest transaction, and false when there is none up to today.
func (b *Book) First() (time.Time, bool) {
	if len(b.entries) == 0 {
		return time.Time{}, false
	}
	day := dateutil.CalendarDayUTC(b.entries[0].of.Date)
	return day, !day.After(b.today)
}

// days returns the transactions of p, those dated after today included.
func (b *Book) days(p Period) []line {
	at := func(day time.Time) int {
		return sort.Search(len(b.entries), func(i int) bool {
			return !dateutil.CalendarDayUTC(b.entries[i].of.Date).Before(day)
		})
	}
	from, to := at(p.From), at(p.To.AddDate(0, 0, 1))
	return b.entries[from:max(from, to)]
}

// All calls fn for every transaction of p up to today with what it counts for, oldest day first, also for
// those that count for nothing. fn must not change them.
func (b *Book) All(p Period, fn func(*domain.Transaction, counted.Entry) error) error {
	days := b.days(p.Until(b.today))
	for i := range days {
		if err := fn(days[i].of, days[i].Entry); err != nil {
			return err
		}
	}
	return nil
}

// Visit calls fn for every entry that counts on one side in p, oldest first, without allocating a
// slice copy. Nothing dated after today counts, nor does a purchase that came back in full.
func (b *Book) Visit(p Period, side Side, fn func(Entry) error) error {
	kind := kindOn(side)
	days := b.days(p.Until(b.today))
	for i := range days {
		if days[i].on(kind) {
			if err := fn(days[i].entry()); err != nil {
				return err
			}
		}
	}
	return nil
}

func kindOn(side Side) counted.Kind {
	if side == In {
		return counted.Income
	}
	return counted.Spent
}

// Entries returns what counts on one side in p, oldest first. Nothing dated after today counts, nor
// does a purchase that came back in full.
func (b *Book) Entries(p Period, side Side) []Entry {
	kind := kindOn(side)
	days := b.days(p.Until(b.today))
	n := 0
	for i := range days {
		if days[i].on(kind) {
			n++
		}
	}
	if n == 0 {
		return nil
	}
	out := make([]Entry, 0, n)
	for i := range days {
		if days[i].on(kind) {
			out = append(out, days[i].entry())
		}
	}
	return out
}

// ForEach visits what counts on one side in p, oldest first, without allocating a slice of entries.
func (b *Book) ForEach(p Period, side Side, fn func(Entry) error) error {
	return b.Visit(p, side, fn)
}

// Sum is a total in the household's currency.
type Sum struct {
	Amount money.Money
	// NoRate lists the currencies, sorted, whose amounts are not in the total because there is no
	// exchange rate for them.
	NoRate []string
	// Count is how often money came in or was paid, those without an exchange rate included. Money back
	// makes spending smaller, but it is no payment.
	Count int
	// Entries is the number of transactions in the total, money back too. Nothing happened when it is 0.
	Entries int
}

// add counts an entry.
func (s *Sum) add(entry counted.Entry) {
	s.Entries++
	if entry.Kind != counted.Spent || entry.IsPayment() {
		s.Count++
	}
}

// Flow is what came in and went out in a period.
type Flow struct {
	In, Out, Kept Sum
}

// Flow adds up p in a single pass over its entries without allocating intermediate slices.
func (b *Book) Flow(p Period) (Flow, error) {
	out := Flow{
		In:   Sum{Amount: money.Zero(b.base)},
		Out:  Sum{Amount: money.Zero(b.base)},
		Kept: Sum{Amount: money.Zero(b.base)},
	}
	var inNoRate, outNoRate map[string]bool
	days := b.days(p.Until(b.today))
	for i := range days {
		entry := &days[i]
		if entry.Own.IsZero() && entry.Value.IsZero() {
			continue
		}
		var sum *Sum
		var without *map[string]bool
		switch entry.Kind {
		case counted.Income:
			sum, without = &out.In, &inNoRate
		case counted.Spent:
			sum, without = &out.Out, &outNoRate
		default:
			continue
		}
		sum.add(entry.Entry)
		if entry.NoRate {
			if *without == nil {
				*without = map[string]bool{}
			}
			(*without)[entry.Own.Currency] = true
			continue
		}
		amount, err := onSide(entry.Kind, entry.Value)
		if err == nil {
			sum.Amount, err = sum.Amount.Add(amount)
		}
		if err != nil {
			return Flow{}, fmt.Errorf("lookback: total: %w", err)
		}
	}
	if len(inNoRate) > 0 {
		out.In.NoRate = slices.Sorted(maps.Keys(inNoRate))
	}
	if len(outNoRate) > 0 {
		out.Out.NoRate = slices.Sorted(maps.Keys(outNoRate))
	}
	var err error
	if out.Kept.Amount, err = out.In.Amount.Sub(out.Out.Amount); err != nil {
		return Flow{}, fmt.Errorf("lookback: kept: %w", err)
	}
	out.Kept.Count, out.Kept.Entries = out.In.Count+out.Out.Count, out.In.Entries+out.Out.Entries
	out.Kept.NoRate = union(out.In.NoRate, out.Out.NoRate)
	return out, nil
}

func (b *Book) sum(entries []counted.Entry) (Sum, error) {
	out := Sum{Amount: money.Zero(b.base)}
	without := map[string]bool{}
	for _, entry := range entries {
		out.add(entry)
		if entry.NoRate {
			without[entry.Own.Currency] = true
			continue
		}
		amount, err := onSide(entry.Kind, entry.Value)
		if err == nil {
			out.Amount, err = out.Amount.Add(amount)
		}
		if err != nil {
			return Sum{}, fmt.Errorf("lookback: total: %w", err)
		}
	}
	out.NoRate = slices.Sorted(maps.Keys(without))
	return out, nil
}

func union(a, b []string) []string {
	if len(a)+len(b) == 0 {
		return nil
	}
	return slices.Compact(slices.Sorted(slices.Values(slices.Concat(a, b))))
}

// Scope tells what a total rests on, and what was left out of it.
type Scope struct {
	// Counted is the number of transactions in the totals, and Accounts that of their accounts.
	Counted, Accounts int
	// Transfers is the number of transfers between own accounts. Both halves of one are counted once
	// when both were asked for.
	Transfers int
	// LeftOut is the number of transactions somebody marked to leave out, and LeftOutSum what they
	// come to, money in and money out added up without their signs.
	LeftOut    int
	LeftOutSum Sum
	// Corrected is the number of times the balance of an account was set right, and CorrectedSum what
	// that added to the balances: negative when they went down. One that changed nothing is not in it.
	Corrected    int
	CorrectedSum Sum
	// Later is the number of transactions dated after today.
	Later int
	// Converted lists the other currencies in the totals, sorted.
	Converted []string
}

// Scope returns what the totals of p rest on.
func (b *Book) Scope(p Period) (Scope, error) {
	var out Scope
	accounts, currencies, seen := map[string]bool{}, map[string]bool{}, map[string]bool{}
	var left, corrections []counted.Entry
	days := b.days(p)
	for i := range days {
		t, entry := days[i].of, days[i].Entry
		switch {
		case dateutil.CalendarDayUTC(t.Date).After(b.today):
			out.Later++
		case entry.Kind == counted.Moved:
			if b.firstHalf(t, seen) {
				out.Transfers++
			}
		case t.IsBalanceCheckpoint():
			if !entry.Own.IsZero() {
				corrections = append(corrections, entry)
			}
		case entry.Kind == counted.Nothing:
			out.LeftOut++
			left = append(left, entry)
		default:
			out.Counted++
			accounts[t.AccountID] = true
			if !entry.NoRate && entry.Own.Currency != b.base {
				currencies[entry.Own.Currency] = true
			}
		}
	}
	for i := range left {
		var err error
		if left[i].Value, err = left[i].Value.AbsChecked(); err != nil {
			return Scope{}, fmt.Errorf("lookback: left out: %w", err)
		}
	}
	var err error
	if out.LeftOutSum, err = b.sum(left); err != nil {
		return Scope{}, err
	}
	out.Corrected, out.Accounts, out.Converted = len(corrections), len(accounts), slices.Sorted(maps.Keys(currencies))
	out.CorrectedSum, err = b.sum(corrections)
	return out, err
}

// firstHalf reports whether a half of a transfer is the one to count. Halves that do not name their
// transfer are told apart by their direction.
func (b *Book) firstHalf(t *domain.Transaction, seen map[string]bool) bool {
	if id := t.TransferGroupID; id != "" {
		before := seen[id]
		seen[id] = true
		return !before
	}
	return !t.Amount.IsPositive() || (b.asked.Account != nil && !b.asked.Account(t.TransferAccountID))
}
