// SPDX-License-Identifier: MIT

package lookback

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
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
func (e Entry) Amount() (money.Money, error) { return e.onSide(e.Value) }

// OwnAmount returns the same in the currency of the transaction.
func (e Entry) OwnAmount() (money.Money, error) { return e.onSide(e.Own) }

func (e Entry) onSide(amount money.Money) (money.Money, error) {
	if e.Kind == counted.Spent {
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
	entries []Entry
}

// New reads all transactions. Links and transactions have to be complete: a refund and its purchase
// can lie in different periods and accounts. The error is an amount too large to work with.
func New(all []domain.Transaction, links []domain.TxnLink, rates currency.Rates, today time.Time, asked Asked) (*Book, error) {
	counter := counted.New(all, links, rates)
	out := &Book{base: rates.Base, today: dateutil.CalendarDayUTC(today), asked: asked}
	order := byDay(all, asked)
	out.entries = make([]Entry, 0, len(order))
	for _, at := range order {
		transaction := all[at]
		entry, err := counter.Count(transaction)
		if err != nil {
			return nil, fmt.Errorf("lookback: %w", err)
		}
		if asked.Line != nil {
			part, fits, err := entry.Of(func(line counted.Line) bool { return asked.Line(transaction, line) })
			if err != nil {
				return nil, fmt.Errorf("lookback: %w", err)
			}
			if !fits {
				continue
			}
			entry = part
		}
		out.entries = append(out.entries, Entry{Transaction: transaction, Entry: entry})
	}
	return out, nil
}

// AsOf returns the same transactions as they count on another day.
func (b *Book) AsOf(today time.Time) *Book {
	out := *b
	out.today = dateutil.CalendarDayUTC(today)
	return &out
}

// byDay returns the places of the transactions of the accounts that were asked for, the oldest day
// first and those of one day as they are. It sorts the places because a transaction is large, and
// moving it takes most of the time.
func byDay(all []domain.Transaction, asked Asked) []int {
	type place struct {
		day time.Time
		at  int
	}
	hasRange := !asked.From.IsZero() && !asked.To.IsZero()
	var from, to time.Time
	capHint := len(all)
	if hasRange {
		from, to = dateutil.CalendarDayUTC(asked.From), dateutil.CalendarDayUTC(asked.To)
		capHint = 0
	}
	places := make([]place, 0, capHint)
	for i := range all {
		if asked.Account != nil && !asked.Account(all[i].AccountID) {
			continue
		}
		day := dateutil.CalendarDayUTC(all[i].Date)
		if hasRange && (day.Before(from) || day.After(to)) {
			continue
		}
		places = append(places, place{day, i})
	}
	slices.SortFunc(places, func(a, b place) int { return cmp.Or(a.day.Compare(b.day), cmp.Compare(a.at, b.at)) })
	out := make([]int, len(places))
	for i, p := range places {
		out[i] = p.at
	}
	return out
}

// First returns the day of the oldest transaction, and false when there is none up to today.
func (b *Book) First() (time.Time, bool) {
	if len(b.entries) == 0 {
		return time.Time{}, false
	}
	day := dateutil.CalendarDayUTC(b.entries[0].Transaction.Date)
	return day, !day.After(b.today)
}

// days returns the transactions of p, those dated after today included.
func (b *Book) days(p Period) []Entry {
	at := func(day time.Time) int {
		i, _ := slices.BinarySearchFunc(b.entries, day, func(e Entry, day time.Time) int {
			return dateutil.CalendarDayUTC(e.Transaction.Date).Compare(day)
		})
		return i
	}
	from, to := at(p.From), at(p.To.AddDate(0, 0, 1))
	return b.entries[from:max(from, to)]
}

// Visit calls fn for every entry that counts on one side in p, oldest first, without allocating a
// slice copy. Nothing dated after today counts, nor does a purchase that came back in full.
func (b *Book) Visit(p Period, side Side, fn func(Entry) error) error {
	kind := counted.Spent
	if side == In {
		kind = counted.Income
	}
	for _, entry := range b.days(p.Until(b.today)) {
		if entry.Kind == kind && (!entry.Own.IsZero() || !entry.Value.IsZero()) {
			if err := fn(entry); err != nil {
				return err
			}
		}
	}
	return nil
}

// Entries returns what counts on one side in p, oldest first. Nothing dated after today counts, nor
// does a purchase that came back in full.
func (b *Book) Entries(p Period, side Side) []Entry {
	kind := counted.Spent
	if side == In {
		kind = counted.Income
	}
	days := b.days(p.Until(b.today))
	n := 0
	for _, entry := range days {
		if entry.Kind == kind && (!entry.Own.IsZero() || !entry.Value.IsZero()) {
			n++
		}
	}
	if n == 0 {
		return nil
	}
	out := make([]Entry, 0, n)
	for _, entry := range days {
		if entry.Kind == kind && (!entry.Own.IsZero() || !entry.Value.IsZero()) {
			out = append(out, entry)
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
	// Count is the number of transactions, those without an exchange rate included.
	Count int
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
	for _, entry := range b.days(p.Until(b.today)) {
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
		sum.Count++
		if entry.NoRate {
			if *without == nil {
				*without = map[string]bool{}
			}
			(*without)[entry.Own.Currency] = true
			continue
		}
		amount, err := entry.Amount()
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
	out.Kept.Count = out.In.Count + out.Out.Count
	out.Kept.NoRate = union(out.In.NoRate, out.Out.NoRate)
	return out, nil
}

func (b *Book) sum(entries []Entry) (Sum, error) {
	out := Sum{Amount: money.Zero(b.base), Count: len(entries)}
	without := map[string]bool{}
	for _, entry := range entries {
		if entry.NoRate {
			without[entry.Own.Currency] = true
			continue
		}
		amount, err := entry.Amount()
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
	var left, corrections []Entry
	for _, entry := range b.days(p) {
		t := entry.Transaction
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
func (b *Book) firstHalf(t domain.Transaction, seen map[string]bool) bool {
	if id := t.TransferGroupID; id != "" {
		before := seen[id]
		seen[id] = true
		return !before
	}
	return !t.Amount.IsPositive() || (b.asked.Account != nil && !b.asked.Account(t.TransferAccountID))
}
