// SPDX-License-Identifier: MIT

package categories

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/catname"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/schedulec"
)

func (s service) Page(ctx context.Context, view View) (Page, error) {
	out, err := query(ctx, s, func(b *books) (Page, error) {
		if err := b.readStamps(); err != nil {
			return Page{}, err
		}
		if err := kernel.Turn(b.r); err != nil {
			return Page{}, err
		}
		v, err := b.view(view)
		if err != nil {
			return Page{}, err
		}
		out := Page{
			Since: b.since(), Today: b.today, CanEdit: s.k.Allows(kernel.EditRecords),
			Standing: b.standing(), Count: len(b.all), Matching: len(v.found), Twins: b.twins(),
		}
		if out.Spending, err = v.side(Spending); err != nil {
			return Page{}, err
		}
		if err := kernel.Turn(b.r); err != nil {
			return Page{}, err
		}
		if out.Income, err = v.side(Income); err != nil {
			return Page{}, err
		}
		if out.Uneven, err = v.unevens(); err != nil {
			return Page{}, err
		}
		out.Missing = slices.Compact(slices.Sorted(slices.Values(slices.Concat(out.Spending.Total.Missing, out.Income.Total.Missing))))
		for _, c := range b.all {
			unused, err := b.unused(c.ID)
			if err != nil {
				return Page{}, err
			}
			if unused {
				out.Unused++
			}
		}
		return out, nil
	})
	if err != nil {
		return Page{}, err
	}
	out.CanAsk = s.canAsk(ctx)
	return out, nil
}

func (b *books) standing() Standing {
	out := Standing{Case: AllFiled, Categories: len(b.all)}
	since, some := b.since(), false
	for _, t := range b.transactions {
		day := dateutil.CalendarDayUTC(t.Date)
		if day.Before(since) || day.After(b.today) || t.IsTransfer() || t.CorrectsBalance() {
			continue
		}
		some = true
		if t.NeedsCategory(b.exists) {
			out.Without++
		}
	}
	switch {
	case len(b.all) == 0:
		out.Case = NoCategories
	case !some:
		out.Case = Waiting
	case out.Without > 0:
		out.Case = SomeWithout
	}
	return out
}

// viewed are the categories with their figures, as one search shows them.
type viewed struct {
	*figures
	last map[string]time.Time
	// maxLast memoizes max LastUsed across each category's subtree.
	maxLast map[string]time.Time
	// found are those the search finds by their name, and all of them without a search.
	found     map[string]bool
	shownMap  map[string]bool
	searching bool
	by        By
	same      map[placed][]string
}

func (b *books) view(ask View) (*viewed, error) {
	book, base, err := b.lookbackOf(lookback.Asked{From: b.since(), To: b.today})
	if err != nil {
		return nil, err
	}
	f, err := b.during(book, base, b.since(), b.today)
	if err != nil {
		return nil, err
	}
	words := catname.Plain(ask.Search)
	v := &viewed{figures: f, last: b.lastUsed(), maxLast: map[string]time.Time{}, found: map[string]bool{}, shownMap: map[string]bool{}, searching: words != "", by: ask.By, same: b.same()}
	for _, c := range b.all {
		if strings.Contains(catname.Plain(c.Name), words) {
			v.found[c.ID] = true
		}
	}
	if v.searching {
		for id := range v.found {
			v.shownMap[id] = true
			for at := b.parent[id]; at != ""; at = b.parent[at] {
				v.shownMap[at] = true
			}
		}
		var markDown func(id string)
		markDown = func(id string) {
			for _, child := range b.in[id] {
				if !v.shownMap[child] {
					v.shownMap[child] = true
				}
				markDown(child)
			}
		}
		for id := range v.found {
			markDown(id)
		}
	}
	return v, nil
}

// singleView computes figures only for id's subtree (used by Category drawer opens).
func (b *books) singleView(id string) (*viewed, error) {
	book, base, err := b.lookbackOf(lookback.Asked{From: b.since(), To: b.today})
	if err != nil {
		return nil, err
	}
	f, err := b.during(book, base, b.since(), b.today)
	if err != nil {
		return nil, err
	}
	inSubtree := make(map[string]bool)
	for _, sub := range b.within(id) {
		inSubtree[sub] = true
	}
	last := map[string]time.Time{}
	for _, t := range b.transactions {
		day := dateutil.CalendarDayUTC(t.Date)
		if day.After(b.today) {
			continue
		}
		for _, cid := range filed(t) {
			if inSubtree[cid] && day.After(last[cid]) {
				last[cid] = day
			}
		}
	}
	return &viewed{figures: f, last: last, maxLast: map[string]time.Time{}, found: map[string]bool{}, shownMap: map[string]bool{}, same: b.same()}, nil
}

// shows reports whether a category is in the list: the search finds it, something it is in, or
// something in it.
func (v *viewed) shows(id string) bool {
	if !v.searching {
		return true
	}
	return v.shownMap[id]
}

func (v *viewed) side(kind Kind) (Side, error) {
	out := Side{Total: v.shown(v.sides[kind])}
	for _, id := range v.in[""] {
		if kindOf(v.byID[id]) != kind || !v.shows(id) {
			continue
		}
		c, err := v.category(id)
		if err != nil {
			return Side{}, err
		}
		out.Categories = append(out.Categories, c)
	}
	out.Categories = v.sorted(out.Categories)
	rest := func(s *sum) *Rest {
		if v.searching || s.count == 0 {
			return nil
		}
		return &Rest{Count: s.count, Total: v.shown(s)}
	}
	out.Without, out.Elsewhere = rest(v.without[kind]), rest(v.elsewhere[kind])
	return out, nil
}

func (v *viewed) category(id string) (Category, error) {
	c := v.byID[id]
	icon, chosen := v.icon(id)
	out := Category{ID: id, Name: c.Name, Kind: kindOf(c), Deductible: deducts(c), Color: v.color(id), Icon: icon, IconChosen: chosen, Twin: len(v.same[v.placed(id)]) > 0, InNames: v.names(v.in[id])}
	var err error
	if out.Stamp, err = v.stampOf(id); err != nil {
		return Category{}, err
	}
	if out.Used, err = v.used(id); err != nil {
		return Category{}, err
	}
	out.LastUsed = v.maxLastUsed(id)
	total, err := v.total(id)
	if err != nil {
		return Category{}, err
	}
	if err := v.read(&out, total, v.own[id]); err != nil {
		return Category{}, err
	}
	if err := v.share(&out); err != nil {
		return Category{}, err
	}
	for _, child := range v.in[id] {
		if !v.shows(child) {
			continue
		}
		in, err := v.category(child)
		if err != nil {
			return Category{}, err
		}
		out.In = append(out.In, in)
	}
	out.In = v.sorted(out.In)
	return out, nil
}

func (v *viewed) maxLastUsed(id string) time.Time {
	if cached, ok := v.maxLast[id]; ok {
		return cached
	}
	best := v.last[id]
	for _, child := range v.in[id] {
		if got := v.maxLastUsed(child); got.After(best) {
			best = got
		}
	}
	v.maxLast[id] = best
	return best
}

// read says how the total of a category is to be read.
func (v *viewed) read(out *Category, total, own *sum) error {
	out.Count = total.count
	switch {
	case total.count == 0 && out.LastUsed.IsZero():
		out.Activity = Untouched
	case total.count == 0 && out.LastUsed.Before(v.since()):
		out.Activity = Dormant
	default:
		out.Activity = Active
	}
	if own != nil && own.count > 0 && v.below[out.ID] > 0 {
		own = &sum{amount: own.amount, missing: own.missing}
	} else {
		own = nil
	}
	if total.amount < 0 {
		out.Activity = CameBack
		var err error
		if total.amount, err = money.Abs(total.amount); err != nil {
			return err
		}
		if own != nil {
			if own.amount, err = money.Sub(0, own.amount); err != nil {
				return err
			}
		}
	}
	out.Total = v.shown(total)
	if own != nil {
		part := v.shown(own)
		out.Own = &part
	}
	return nil
}

func (s service) Category(ctx context.Context, id string) (Details, error) {
	return query(ctx, s, func(b *books) (Details, error) {
		if !b.exists(id) {
			return Details{}, kernel.ErrNotFound
		}
		v, err := b.singleView(id)
		if err != nil {
			return Details{}, err
		}
		out := Details{Since: b.since(), Today: b.today, CanEdit: s.k.Allows(kernel.EditRecords)}
		if out.Category, err = v.category(id); err != nil {
			return Details{}, err
		}
		if above := b.parent[id]; above != "" {
			part, err := b.choice(above)
			if err != nil {
				return Details{}, err
			}
			out.PartOf = &part
		}
		uses, err := b.uses()
		if err != nil {
			return Details{}, err
		}
		out.Uses = uses[id]
		if out.Budgeted = out.Kind == Income; out.Budgeted {
			return out, nil
		}
		method, err := kernelread.BudgetMethod(b.r)
		if err != nil {
			return Details{}, err
		}
		budgets, err := kernel.List(b.r, kernel.Budgets)
		if err != nil {
			return Details{}, err
		}
		// The flex method has one amount for all everyday spending and leaves no category without a plan.
		out.Budgeted = method == budgeting.MethodFlex || slices.ContainsFunc(budgets, func(budget domain.Budget) bool { return covers(b.all, budget)[id] })
		out.Tax, err = b.taxWith(b.byID[id], v.book, v.base)
		return out, err
	})
}

// covers returns the categories whose spending a budget counts.
func covers(all []domain.Category, budget domain.Budget) map[string]bool {
	return categorytree.DescendantsOfAll(all, budget.TrackedCategoryIDs())
}

func (b *books) taxWith(c domain.Category, book *lookback.Book, base string) (*Tax, error) {
	if !c.Deductible {
		return &Tax{}, nil
	}
	out := &Tax{Deductible: true}
	if line, ok := schedulec.LineOf(string(c.TaxLine), b.today.Year()); ok {
		out.Line = TaxLine{Key: string(c.TaxLine), Number: line.Code}
	}
	yearFrom := lookback.Year(b.today.Year()).From
	sheltered, err := b.sheltered()
	if err != nil {
		return nil, err
	}
	var year *figures
	if book != nil && len(sheltered) == 0 && !yearFrom.Before(b.since()) {
		year, err = b.during(book, base, yearFrom, b.today)
	} else {
		year, err = b.thisYear()
	}
	if err != nil {
		return nil, err
	}
	own := year.own[c.ID]
	if own == nil {
		own = &sum{}
	}
	spent := year.shown(own)
	out.Sum = &spent
	return out, nil
}

func (s service) Choices(ctx context.Context, ask Ask) ([]Choice, error) {
	return query(ctx, s, func(b *books) ([]Choice, error) {
		if err := b.readStamps(); err != nil {
			return nil, err
		}
		return b.choices(ask)
	})
}

// shift says by how much the deductible spending of this year changes when it becomes that of others.
// The maps say of a category whether its spending counts, before and after.
func (b *books) shift(before, after map[string]bool) (TaxShift, error) {
	if maps.Equal(before, after) {
		return TaxShift{}, nil
	}
	year, err := b.thisYear()
	if err != nil {
		return TaxShift{}, err
	}
	var total sum
	for _, change := range []struct {
		from, unless map[string]bool
		sign         int64
	}{{after, before, 1}, {before, after, -1}} {
		for id, counts := range change.from {
			own := year.own[id]
			if own == nil || !counts || change.unless[id] {
				continue
			}
			var delta int64
			var err error
			if change.sign > 0 {
				delta, err = money.Add(total.amount, own.amount)
			} else {
				delta, err = money.Sub(total.amount, own.amount)
			}
			if err != nil {
				return TaxShift{}, err
			}
			total.amount = delta
			if len(own.missing) > 0 && total.missing == nil {
				total.missing = map[string]bool{}
			}
			maps.Copy(total.missing, own.missing)
		}
	}
	size, err := money.Abs(total.amount)
	if err != nil || size == 0 {
		return TaxShift{}, err
	}
	changed := total
	changed.amount = size
	amount := year.shown(&changed)
	if total.amount > 0 {
		return TaxShift{Adds: &amount}, nil
	}
	return TaxShift{Drops: &amount}, nil
}
