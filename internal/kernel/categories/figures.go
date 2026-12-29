// SPDX-License-Identifier: MIT

package categories

import (
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

// months is how many months the figures are about, the running one included.
const months = 12

// sum is an amount in the household's currency, the currencies that are not in it, and how many
// transactions it is made of.
type sum struct {
	amount  int64
	missing map[string]bool
	count   int
}

func (s *sum) add(amount int64, missing map[string]bool) error {
	total, err := money.Add(s.amount, amount)
	if err != nil {
		return err
	}
	if s.amount = total; len(missing) > 0 && s.missing == nil {
		s.missing = map[string]bool{}
	}
	maps.Copy(s.missing, missing)
	return nil
}

// figures are what the categories came to in a stretch of days.
type figures struct {
	*books
	base string
	// own is what is filed in a category itself, other what went the other way in it, and without
	// and elsewhere what belongs to no category of a side.
	own, other         map[string]*sum
	sides              map[Kind]*sum
	without, elsewhere map[Kind]*sum
	// counts is the number of transactions of a category with those in it, and below that of those in
	// it alone. One with lines in several of them counts once.
	counts, below map[string]int
	// uneven are the transactions whose parts do not add up to them.
	uneven []lookback.Entry
	// totals memoizes recursive subtree totals so deep trees are summed once.
	totals map[string]sum
	// refunded marks categories that had at least one own-side non-excluded transaction participating
	// in a refund link during the period (so Count == 0 means fully refunded, not excluded-only).
	refunded map[string]bool
}

// during adds up what was spent and came in from one day to another.
func (b *books) during(book *lookback.Book, base string, from, to time.Time) (*figures, error) {
	f := &figures{
		books: b, base: base, own: map[string]*sum{}, other: map[string]*sum{}, sides: map[Kind]*sum{Spending: {}, Income: {}},
		without: map[Kind]*sum{Spending: {}, Income: {}}, elsewhere: map[Kind]*sum{Spending: {}, Income: {}},
		counts: map[string]int{}, below: map[string]int{},
	}
	period := lookback.Period{From: from, To: to}
	for kind, side := range map[Kind]lookback.Side{Spending: lookback.Out, Income: lookback.In} {
		if err := book.Visit(period, side, func(entry lookback.Entry) error {
			return f.file(kind, entry)
		}); err != nil {
			return nil, err
		}
	}
	return f, nil
}

// file adds a transaction to the side it is on and each of its lines to the category it is in.
func (f *figures) file(kind Kind, entry lookback.Entry) error {
	if uneven(entry) {
		f.uneven = append(f.uneven, entry)
	}
	var touched []*sum
	var within, under []string
	for _, line := range entry.Lines {
		amount, missing, err := valueOf(entry, line)
		if err != nil {
			return err
		}
		c, there := f.byID[line.CategoryID]
		into := f.without[kind]
		switch {
		case there && kindOf(c) != kind:
			into = f.elsewhere[kind]
			other := f.other[c.ID]
			if other == nil {
				other = &sum{}
				f.other[c.ID] = other
			}
			if err := other.add(amount, missing); err != nil {
				return err
			}
			other.count++
		case there:
			if into = f.own[c.ID]; into == nil {
				into = &sum{}
				f.own[c.ID] = into
			}
			within = withOne(within, c.ID)
			for at := f.parent[c.ID]; at != ""; at = f.parent[at] {
				within, under = withOne(within, at), withOne(under, at)
			}
		}
		for _, to := range []*sum{into, f.sides[kind]} {
			if err := to.add(amount, missing); err != nil {
				return err
			}
			touched = withOne(touched, to)
		}
	}
	for _, to := range touched {
		to.count++
	}
	for _, id := range within {
		f.counts[id]++
	}
	for _, id := range under {
		f.below[id]++
	}
	return nil
}

// withOne adds a thing to a list that does not have it.
func withOne[T comparable](list []T, one T) []T {
	if slices.Contains(list, one) {
		return list
	}
	return append(list, one)
}

// valueOf returns what a line counts for: spending as an amount above zero.
func valueOf(entry lookback.Entry, line counted.Line) (int64, map[string]bool, error) {
	if entry.NoRate {
		return 0, map[string]bool{entry.Own.Currency: true}, nil
	}
	value := line.Value
	if entry.Kind == counted.Spent {
		var err error
		if value, err = value.NegChecked(); err != nil {
			return 0, nil, err
		}
	}
	return value.Amount, nil, nil
}

// total returns what is in a category and everything in it: its own part and the totals of its
// subcategories. Proved in formal/lean/CashFlux/Categories.lean.
func (f *figures) total(id string) (*sum, error) {
	if known, ok := f.totals[id]; ok {
		return &known, nil
	}
	out := &sum{count: f.counts[id]}
	if own := f.own[id]; own != nil {
		if err := out.add(own.amount, own.missing); err != nil {
			return nil, err
		}
	}
	for _, child := range f.in[id] {
		in, err := f.total(child)
		if err != nil {
			return nil, err
		}
		if err := out.add(in.amount, in.missing); err != nil {
			return nil, err
		}
	}
	if f.totals == nil {
		f.totals = map[string]sum{}
	}
	f.totals[id] = *out
	return out, nil
}

// otherTotal returns what went the other way in a category and everything in it.
func (f *figures) otherTotal(id string) (*sum, error) {
	out := &sum{}
	if own := f.other[id]; own != nil {
		if err := out.add(own.amount, own.missing); err != nil {
			return nil, err
		}
		out.count += own.count
	}
	for _, child := range f.in[id] {
		in, err := f.otherTotal(child)
		if err != nil {
			return nil, err
		}
		if err := out.add(in.amount, in.missing); err != nil {
			return nil, err
		}
		out.count += in.count
	}
	return out, nil
}

func (f *figures) shown(s *sum) kernel.Total {
	return kernel.Total{Amount: money.New(s.amount, f.base), Missing: slices.Sorted(maps.Keys(s.missing))}
}

// lastUsed returns the day of the latest transaction of each category itself, up to today.
func (b *books) lastUsed() map[string]time.Time {
	out := map[string]time.Time{}
	for _, t := range b.transactions {
		day := dateutil.CalendarDayUTC(t.Date)
		if day.After(b.today) {
			continue
		}
		for _, id := range filed(t) {
			if day.After(out[id]) {
				out[id] = day
			}
		}
	}
	return out
}

// filed returns the categories a transaction counts in: those of its lines when they add up, else its
// own.
func filed(t domain.Transaction) []string {
	if !t.HasSplits() || !domain.SplitsReconcile(t.Amount, t.Splits) {
		return []string{t.CategoryID}
	}
	var out []string
	for _, line := range t.Splits {
		out = append(out, line.CategoryID)
	}
	return out
}

// lookback returns a lookback book narrowed to what is asked for, while keeping refund/link counting
// across all transactions.
func (b *books) lookback(asked lookback.Asked) (*lookback.Book, string, error) {
	household, err := kernel.Settings(b.r)
	if err != nil {
		return nil, "", err
	}
	links, err := kernel.List(b.r, kernel.TxnLinks)
	if err != nil {
		return nil, "", err
	}
	book, err := lookback.New(b.transactions, links, kernelread.Rates(household), b.today, asked)
	return book, household.BaseCurrency, err
}

// refundedIn marks categories (and their ancestors) that had an own-side, report-counted,
// non-transfer transaction participating in a refund link within [from, to].
func (b *books) refundedIn(from, to time.Time) (map[string]bool, error) {
	links, err := kernel.List(b.r, kernel.TxnLinks)
	if err != nil {
		return nil, err
	}
	linked := map[string]bool{}
	for _, link := range links {
		if link.Kind == domain.TxnLinkRefundPair && len(link.TxnIDs) == 2 {
			linked[link.TxnIDs[0]], linked[link.TxnIDs[1]] = true, true
		}
	}
	out := map[string]bool{}
	if len(linked) == 0 {
		return out, nil
	}
	mark := func(id string, amount money.Money) {
		c, ok := b.byID[id]
		if !ok || amount.IsZero() {
			return
		}
		if (kindOf(c) == Spending && !amount.IsNegative()) || (kindOf(c) == Income && !amount.IsPositive()) {
			return
		}
		out[id] = true
		for at := b.parent[id]; at != ""; at = b.parent[at] {
			out[at] = true
		}
	}
	for _, t := range b.transactions {
		if !linked[t.ID] || !t.CountsInReports() || t.IsTransfer() || t.CorrectsBalance() {
			continue
		}
		day := dateutil.CalendarDayUTC(t.Date)
		if day.Before(from) || day.After(to) {
			continue
		}
		if t.HasSplits() && domain.SplitsReconcile(t.Amount, t.Splits) {
			for _, line := range t.Splits {
				mark(line.CategoryID, line.Amount)
			}
			continue
		}
		mark(t.CategoryID, t.Amount)
	}
	return out, nil
}

// since is the first day of the figures.
func (b *books) since() time.Time { return lookback.LastMonths(b.today, months).From }

// sheltered returns the retirement accounts. What is paid inside one cannot be deducted, see reports.
func (b *books) sheltered() (map[string]bool, error) {
	accounts, err := kernel.List(b.r, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, a := range accounts {
		if a.Type == domain.TypeRetirement {
			out[a.ID] = true
		}
	}
	return out, nil
}

// lately adds up what was spent and came in in the last months.
func (b *books) lately() (*figures, error) {
	book, base, err := b.lookback(lookback.Asked{From: b.since(), To: b.today})
	if err != nil {
		return nil, err
	}
	f, err := b.during(book, base, b.since(), b.today)
	if err != nil {
		return nil, err
	}
	f.refunded, err = b.refundedIn(b.since(), b.today)
	return f, err
}

// thisYear adds up what was spent from January 1 to today, for taxes.
func (b *books) thisYear() (*figures, error) {
	sheltered, err := b.sheltered()
	if err != nil {
		return nil, err
	}
	from := lookback.Year(b.today.Year()).From
	asked := lookback.Asked{From: from, To: b.today}
	if len(sheltered) > 0 {
		asked.Line = func(on domain.Transaction, _ counted.Line) bool { return !sheltered[on.AccountID] }
	}
	book, base, err := b.lookback(asked)
	if err != nil {
		return nil, err
	}
	return b.during(book, base, from, b.today)
}
