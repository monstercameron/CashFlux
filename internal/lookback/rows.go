// SPDX-License-Identifier: MIT

package lookback

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Part is how much of a line belongs to a row. Only the proportion of the weights matters.
type Part struct {
	Key    string
	Weight int64
	// Out says that nobody asked for this share: it is in no row, with an exchange rate or without.
	Out bool
}

// By says which rows a line of a transaction belongs to.
type By func(domain.Transaction, counted.Line) []Part

// Whole puts lines into one row each.
func Whole(key func(domain.Transaction, counted.Line) string) By {
	return func(t domain.Transaction, line counted.Line) []Part {
		return []Part{{Key: key(t, line), Weight: 1}}
	}
}

// ByCategory gives every category a row, under the key root returns for it: its own id, or that of
// the category above it.
func ByCategory(root func(categoryID string) string) By {
	return Whole(func(_ domain.Transaction, line counted.Line) string { return root(line.CategoryID) })
}

// ByTransaction gives every transaction a row of its own, under its id.
func ByTransaction() By {
	return Whole(func(t domain.Transaction, _ counted.Line) string { return t.ID })
}

// ByShop gives every payee a row, resolved by resolve (or raw when nil), lower-cased.
func ByShop(resolve func(string) string) By {
	return Whole(func(t domain.Transaction, _ counted.Line) string {
		raw := cmp.Or(strings.TrimSpace(t.Payee), strings.TrimSpace(t.Desc))
		if resolve != nil {
			raw = resolve(raw)
		}
		return strings.ToLower(strings.TrimSpace(raw))
	})
}

// SeveralTags is the key of transactions with more than one tag. They would count twice under each
// of their tags. A tag cannot contain a line break.
const SeveralTags = "\n"

// ByTag gives every tag a row. Without a tag the key is empty.
func ByTag() By {
	return Whole(func(t domain.Transaction, _ counted.Line) string {
		var tag string
		for _, next := range domain.PersonTags(t.Tags) {
			next = strings.TrimSpace(next)
			switch {
			case next == "" || strings.EqualFold(next, tag):
			case tag != "":
				return SeveralTags
			default:
				tag = next
			}
		}
		return tag
	})
}

// ByPerson gives every person a row. A line belongs to the person named on it, else to the people
// of the transaction, else to the sole owner of its account, matching
// domain.Transaction.EffectiveLineOwners. accounts is required so unassigned payments on a solo
// account belong to that account's owner. weights says how several people share; nil means in
// equal parts. Without a person the key is empty.
func ByPerson(accounts map[string]domain.Account, weights func(domain.Transaction) map[string]int64) By {
	return func(t domain.Transaction, line counted.Line) []Part {
		owners := slices.Sorted(slices.Values(t.EffectiveLineOwners(line.Split, accounts[t.AccountID])))
		if len(owners) == 0 {
			return []Part{{Weight: 1}}
		}
		if len(owners) == 1 {
			return []Part{{Key: owners[0], Weight: 1}}
		}
		var agreed map[string]int64
		if weights != nil {
			agreed = weights(t)
		}
		out := make([]Part, 0, len(owners))
		var sum int64
		for _, owner := range owners {
			weight := max(agreed[owner], 0)
			sum += weight
			out = append(out, Part{Key: owner, Weight: weight})
		}
		if sum <= 0 {
			for i := range out {
				out[i].Weight = 1
			}
		}
		return out
	}
}

// Row is a part of a total.
type Row struct {
	Key string
	// NoRate is the currency of a row that is not in the total, because there is no exchange rate
	// for it. Amount is in that currency then, and Key is empty.
	NoRate string
	Amount money.Money
	// Count is the number of transactions in the row, money back too.
	Count int
}

// Rows splits the total of one side of p. The rows without NoRate add up to it, less what is Out. The
// largest is first. What has no exchange rate comes last, in one row for each currency.
func (b *Book) Rows(p Period, side Side, by By) ([]Row, error) {
	rows := map[rowID]*Row{}
	err := b.Visit(p, side, func(entry Entry) error {
		touched := map[rowID]bool{}
		add := func(id rowID, amount money.Money) error {
			row := rows[id]
			if row == nil {
				row = &Row{Key: id.key, NoRate: id.noRate, Amount: money.Zero(amount.Currency)}
				rows[id] = row
			}
			if !touched[id] {
				touched[id] = true
				row.Count++
			}
			var err error
			row.Amount, err = row.Amount.Add(amount)
			return err
		}
		if err := entry.share(by, add); err != nil {
			return fmt.Errorf("lookback: rows: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := make([]Row, 0, len(rows))
	for _, row := range rows {
		out = append(out, *row)
	}
	slices.SortFunc(out, func(a, b Row) int {
		return cmp.Or(cmp.Compare(a.NoRate, b.NoRate), cmp.Compare(b.Amount.Amount, a.Amount.Amount), cmp.Compare(a.Key, b.Key))
	})
	return out, nil
}

type rowID struct{ key, noRate string }

// Share returns what the rows of by get of an entry together, and false when all of it is Out. It is in
// the household's currency, or in that of the transaction when there is no exchange rate for it.
func (e Entry) Share(by By) (sum money.Money, some bool, err error) {
	err = e.share(by, func(_ rowID, amount money.Money) (err error) {
		if !some {
			sum, some = amount, true
			return nil
		}
		sum, err = sum.Add(amount)
		return err
	})
	if err != nil {
		return money.Money{}, false, fmt.Errorf("lookback: share: %w", err)
	}
	return sum, some, nil
}

// share hands the amounts of an entry to the rows they belong to. It is the one place that decides
// whether an amount belongs to a row, so that what has no exchange rate cannot get lost on the way.
func (e Entry) share(by By, add func(rowID, money.Money) error) error {
	put := func(part Part, amount money.Money) error {
		switch {
		case part.Out:
			return nil
		case e.NoRate:
			return add(rowID{noRate: amount.Currency}, amount)
		}
		return add(rowID{key: part.Key}, amount)
	}
	for _, line := range e.Lines {
		value := line.Value
		if e.NoRate {
			value = line.Own
		}
		amount, err := onSide(e.Kind, value)
		if err != nil {
			return err
		}
		parts := by(e.Transaction, line)
		if len(parts) == 1 && parts[0].Weight > 0 {
			// Nearly every line goes to one row, and all of an amount needs no dividing.
			if err := put(parts[0], amount); err != nil {
				return err
			}
			continue
		}
		weights := make([]int64, len(parts))
		for i, part := range parts {
			weights[i] = part.Weight
		}
		shares, err := money.Allocate(amount.Amount, weights)
		if err != nil {
			return err
		}
		for i, share := range shares {
			if err := put(parts[i], money.New(share, amount.Currency)); err != nil {
				return err
			}
		}
	}
	return nil
}

// Shares divides whole among rows in proportion to their amounts, so that the shares add up to it.
// With 100 for whole they are percentages. A row without an exchange rate has none and gets 0. The
// result is nil when there is nothing to divide, or when a row is below zero: parts of a whole cannot
// be.
func Shares(rows []Row, whole int64) ([]int64, error) {
	weights := make([]int64, len(rows))
	some := false
	for i, row := range rows {
		switch {
		case row.NoRate != "":
		case row.Amount.IsNegative():
			return nil, nil
		case row.Amount.IsPositive():
			weights[i], some = row.Amount.Amount, true
		}
	}
	if !some {
		return nil, nil
	}
	shares, err := money.Allocate(whole, weights)
	if err != nil {
		return nil, fmt.Errorf("lookback: shares: %w", err)
	}
	return shares, nil
}

// Largest keeps the first most rows and joins the others with an exchange rate into one, which is
// returned on its own. It is nil when there are none.
func Largest(rows []Row, most int) (kept []Row, rest *Row, err error) {
	for _, row := range rows {
		switch {
		case row.NoRate != "" || len(kept) < most:
			kept = append(kept, row)
		case rest == nil:
			rest = &Row{Amount: row.Amount, Count: row.Count}
		default:
			rest.Count += row.Count
			if rest.Amount, err = rest.Amount.Add(row.Amount); err != nil {
				return nil, nil, fmt.Errorf("lookback: the rest: %w", err)
			}
		}
	}
	return kept, rest, nil
}

// Change is a row and what the same row came to before.
type Change struct {
	Row
	Before, Change money.Money
	// New means that there was nothing in the row before.
	New bool
}

// Changes joins the rows of two periods. A row that is only in the earlier one is in the result with
// nothing in Amount. The order is that of now, then of before.
func Changes(now, before []Row) ([]Change, error) {
	earlier := map[rowID]Row{}
	for _, row := range before {
		earlier[rowID{row.Key, row.NoRate}] = row
	}
	var out []Change
	add := func(row, was Row, isNew bool) error {
		change, err := row.Amount.Sub(was.Amount)
		if err != nil {
			return fmt.Errorf("lookback: change: %w", err)
		}
		out = append(out, Change{Row: row, Before: was.Amount, Change: change, New: isNew})
		return nil
	}
	for _, row := range now {
		id := rowID{row.Key, row.NoRate}
		was, found := earlier[id]
		if !found {
			was.Amount = money.Zero(row.Amount.Currency)
		}
		if err := add(row, was, !found); err != nil {
			return nil, err
		}
		delete(earlier, id)
	}
	for _, row := range before {
		if _, gone := earlier[rowID{row.Key, row.NoRate}]; gone {
			nothing := Row{Key: row.Key, NoRate: row.NoRate, Amount: money.Zero(row.Amount.Currency)}
			if err := add(nothing, row, false); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// MostChanged returns the row that grew most, or with fell the one that fell most, and false when
// none did. Rows without an exchange rate are not considered.
func MostChanged(changes []Change, fell bool) (Change, bool) {
	var best Change
	found := false
	for _, change := range changes {
		amount, than := change.Change.Amount, best.Change.Amount
		if change.NoRate == "" && ((fell && amount < than) || (!fell && amount > than)) {
			best, found = change, true
		}
	}
	return best, found
}

// Moved returns the row that changed most, up or down, and false when none did. Of two that changed alike it
// is the first. Rows without an exchange rate are not considered.
func Moved(changes []Change) (Change, bool) {
	var best Change
	for _, change := range changes {
		if change.NoRate == "" && size(change.Change.Amount) > size(best.Change.Amount) {
			best = change
		}
	}
	return best, !best.Change.IsZero()
}

// SortByChange puts the rows that changed most first, up or down, and those without an exchange rate
// last.
func SortByChange(changes []Change) {
	slices.SortStableFunc(changes, func(a, b Change) int {
		return cmp.Or(cmp.Compare(a.NoRate, b.NoRate), cmp.Compare(size(b.Change.Amount), size(a.Change.Amount)))
	})
}

// size is the magnitude of an amount. It does not overflow.
func size(amount int64) uint64 {
	if amount == math.MinInt64 {
		return 1 << 63
	}
	if amount < 0 {
		return size(-amount)
	}
	return uint64(amount)
}

// OutOf says what each part of total comes to out of whole: with a hundred, where every hundred went.
// The parts have to add up to total, which is above zero, and may be below zero themselves. The
// results come to exactly whole: each is what the rounded running total gains by its part, as in
// package counted.
func OutOf(whole, total int64, parts []int64) ([]int64, error) {
	out := make([]int64, len(parts))
	var sum, before int64
	for i, part := range parts {
		var err error
		if sum, err = money.Add(sum, part); err != nil {
			return nil, fmt.Errorf("lookback: out of %d: %w", whole, err)
		}
		now, err := money.MulDiv(sum, whole, total, money.RoundHalfAwayFromZero)
		if err != nil {
			return nil, fmt.Errorf("lookback: out of %d: %w", whole, err)
		}
		if out[i], err = money.Sub(now, before); err != nil {
			return nil, fmt.Errorf("lookback: out of %d: %w", whole, err)
		}
		before = now
	}
	return out, nil
}

// Currencies returns the currencies of the rows without an exchange rate, sorted.
func Currencies(rows []Row) []string {
	found := map[string]bool{}
	for _, row := range rows {
		if row.NoRate != "" {
			found[row.NoRate] = true
		}
	}
	return slices.Sorted(maps.Keys(found))
}
