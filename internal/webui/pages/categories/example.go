// SPDX-License-Identifier: MIT

package categories

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/money"
)

// exampleGlyphs is the fixed list of glyph names for the preview example.
var exampleGlyphs = []string{
	"groceries", "eating-out", "coffee", "home", "rent", "power", "water", "phone", "internet",
	"car", "fuel", "transit", "travel", "health", "medicine", "fitness", "clothes", "children",
	"pets", "gifts", "education", "books", "music", "films", "games", "garden", "tools", "cleaning",
	"shopping", "insurance", "taxes", "bank", "debt", "savings", "investments", "salary", "bonus",
	"refund", "work", "donation", "beauty", "subscriptions", "party", "other-income", "other",
}

// Example answers with made-up records, so that the page can be built and looked at before the
// kernel has the area. Only the preview shows it, and it goes away with the first real answer.
func Example() categories.API {
	now, before := time.Date(2026, time.December, 9, 0, 0, 0, 0, time.UTC), time.Date(2024, time.March, 9, 0, 0, 0, 0, time.UTC)
	use := func(kind categories.UseKind, name string) categories.Use {
		return categories.Use{Kind: kind, ID: strings.ToLower(name), Name: name, Count: 1}
	}
	rules := categories.Use{Kind: categories.UsedByRules, Count: 3}
	return &example{items: []item{
		{id: "food", name: "Food", icon: "groceries", own: 12000, count: 4, last: now, uses: []categories.Use{use(categories.UsedByBudget, "Food"), rules}},
		{id: "eating", name: "Eating out", icon: "eating-out", in: "food", own: 231000, count: 61, last: now, uses: []categories.Use{use(categories.UsedByBudget, "Eating out"), rules}},
		{id: "groceries", name: "Groceries", in: "food", own: 571000, count: 149, last: now, uses: []categories.Use{{Kind: categories.UsedByEssentials, Count: 1}}},
		{id: "around", name: "Getting around", icon: "car"},
		{id: "gas", name: "Gas", in: "around", own: 50000, count: 12, last: now},
		{id: "gas2", name: "Gas", in: "around", own: 33000, count: 7, last: now},
		{id: "repairs", name: "Repairs", in: "around", own: 148000, count: 2, last: now},
		{id: "gifts", name: "Gifts", count: 3, last: before},
		{id: "home", name: "Home", icon: "home"},
		{id: "rent", name: "Rent", in: "home", own: 2280000, count: 12, last: now, uses: []categories.Use{use(categories.UsedByBill, "Rent for the flat")}},
		{id: "utilities", name: "Utilities", icon: "power", in: "home", own: 363800, count: 24, last: now, uses: []categories.Use{use(categories.UsedByGoal, "Lower bills"), use(categories.UsedByFavorite, "Power company"), use(categories.UsedByFilter, "Bills this year")}},
		{id: "pets", name: "Pets"},
		{id: "returns", name: "Returns and deposits", icon: "refund", own: 4000, back: true, count: 2, last: now},
		{id: "school", name: "School trips, music lessons and everything the children need for them", icon: "children", own: 128405, count: 19, last: now, missing: []string{"CHF"}},
		{id: "swiss", name: "Skiing in Switzerland", icon: "travel", count: 6, last: now, missing: []string{"CHF"}},
		{id: "work", name: "Work", icon: "work"},
		{id: "office", name: "Office", in: "work", own: 45000, count: 9, last: now, deductible: true, line: "18"},
		{id: "travel", name: "Travel", in: "work", own: 75000, count: 3, last: now, deductible: true, line: "24a"},
		{id: "salary", name: "Salary", icon: "salary", kind: categories.Income, own: 4800000, count: 12, last: now, uses: []categories.Use{{Kind: categories.UsedByIncome, Count: 1}}},
		{id: "house", name: "Sale of the house", kind: categories.Income, own: 123456789, count: 1, last: now},
		{id: "other", name: "Other income", kind: categories.Income},
		{id: "interest", name: "Interest", kind: categories.Income, in: "other", own: 360000, count: 12, last: now},
	}}
}

// example keeps its records in memory. Its figures are simple sums; the kernel counts the ledger.
// It answers what the page asks, which is not yet what a merge or an edit would change.
type example struct {
	categories.API
	mu    sync.Mutex
	items []item
}

type item struct {
	id, name, in, line, icon string
	kind                     categories.Kind // Spending when it is empty
	own                      int64
	count                    int
	last                     time.Time
	back, deductible         bool
	missing                  []string
	uses                     []categories.Use
	stamp                    kernel.Stamp
}

func (i item) side() categories.Kind {
	if i.kind == "" {
		return categories.Spending
	}
	return i.kind
}

func (i item) used() bool { return i.count > 0 || len(i.uses) > 0 }

func (e *example) lock() (unlock func()) { e.mu.Lock(); return e.mu.Unlock }

func (*example) Missing(context.Context) ([]categories.MissingRef, error) { return nil, nil }
func (*example) RepairMissing(context.Context) (categories.Repaired, error) {
	return categories.Repaired{}, nil
}

func refused(field, code string) error {
	var problems kernel.Problems
	problems.Add(field, code)
	return problems.Err()
}

// unused reports a category nothing uses and with nothing in it.
func (e *example) unused(i item) bool {
	return !i.used() && !slices.ContainsFunc(e.items, func(c item) bool { return c.in == i.id })
}

func dollars(cents int64, missing ...string) kernel.Total {
	return kernel.Total{Amount: money.New(cents, "USD"), Missing: missing}
}

func (e *example) find(id string) int {
	return slices.IndexFunc(e.items, func(i item) bool { return i.id == id })
}

func (e *example) category(i item, search string) categories.Category {
	icon := exampleIcon(i)
	out := categories.Category{ID: i.id, Name: i.name, Stamp: i.stamp, Kind: i.side(), Count: i.count, LastUsed: i.last, Used: i.used(), Deductible: i.deductible, Icon: icon, IconChosen: i.icon != ""}
	out.Twin = slices.ContainsFunc(e.items, func(o item) bool { return o.id != i.id && o.name == i.name && o.in == i.in })
	sum, missing := i.own, slices.Clone(i.missing)
	for _, child := range e.items {
		if child.in != i.id {
			continue
		}
		in := e.category(child, search)
		sum += in.Total.Amount.Amount
		out.Count += in.Count
		if in.LastUsed.After(out.LastUsed) {
			out.LastUsed = in.LastUsed
		}
		missing = append(missing, in.Total.Missing...)
		out.InNames = append(out.InNames, in.Name)
		if len(in.In) > 0 || e.matches(child, search) || e.matches(i, search) {
			out.In = append(out.In, in)
		}
	}
	out.Total = dollars(sum, missing...)
	if i.own > 0 && sum > i.own {
		own := dollars(i.own, i.missing...)
		out.Own = &own
	}
	switch {
	case out.LastUsed.IsZero():
		out.Activity = categories.Untouched
	case out.LastUsed.Year() < 2025:
		out.Activity = categories.Dormant
	case i.back:
		out.Activity = categories.CameBack
	default:
		out.Activity = categories.Active
	}
	return out
}

func (e *example) matches(i item, search string) bool {
	return strings.Contains(strings.ToLower(i.name), strings.ToLower(strings.TrimSpace(search)))
}

func (e *example) Page(_ context.Context, view categories.View) (categories.Page, error) {
	defer e.lock()()
	out := categories.Page{
		Since: exampleSince, Today: exampleToday, CanEdit: true, CanAsk: true, Count: len(e.items), Missing: []string{"CHF"},
		Standing: categories.Standing{Case: categories.SomeWithout, Without: 18, Categories: len(e.items)},
		Spending: categories.Side{Total: dollars(3964405, "CHF")}, Income: categories.Side{Total: dollars(128619289)},
	}
	if e.find("gas") >= 0 && e.find("gas2") >= 0 {
		out.Twins = []categories.Twin{{ID: "gas2", IntoID: "gas", Name: "Gas", Parent: "Getting around"}}
	}
	for _, i := range e.items {
		if e.matches(i, view.Search) {
			out.Matching++
		}
		if e.unused(i) {
			out.Unused++
		}
		c := e.category(i, view.Search)
		side := &out.Spending
		if c.Kind == categories.Income {
			side = &out.Income
		}
		if i.in == "" && (len(c.In) > 0 || e.matches(i, view.Search)) {
			side.Categories = append(side.Categories, c)
		}
	}
	ordered(out.Spending.Categories, view.By)
	ordered(out.Income.Categories, view.By)
	if view.Search == "" {
		out.Spending.Without = &categories.Rest{Count: 18, Total: dollars(31200)}
		out.Income.Elsewhere = &categories.Rest{Count: 1, Total: dollars(2500)}
	}
	return out, nil
}

// ordered puts the largest first. The records are in the order of their names.
func ordered(list []categories.Category, by categories.By) {
	if by == categories.ByName {
		return
	}
	slices.SortStableFunc(list, func(a, b categories.Category) int { return cmp.Compare(b.Total.Amount.Amount, a.Total.Amount.Amount) })
	for _, c := range list {
		ordered(c.In, by)
	}
}

var (
	exampleSince = time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	exampleToday = time.Date(2026, time.December, 22, 0, 0, 0, 0, time.UTC)
	exampleLines = []categories.TaxLine{{Key: "8", Number: "8"}, {Key: "18", Number: "18"}, {Key: "24a", Number: "24a"}, {Key: "27a", Number: "27b"}}
)

func (e *example) Category(_ context.Context, id string) (categories.Details, error) {
	defer e.lock()()
	at := e.find(id)
	if at < 0 {
		return categories.Details{}, kernel.ErrNotFound
	}
	i := e.items[at]
	out := categories.Details{Category: e.category(i, ""), Since: exampleSince, Today: exampleToday, CanEdit: true, Uses: i.uses}
	out.Budgeted = out.Kind == categories.Income || slices.ContainsFunc(i.uses, func(u categories.Use) bool { return u.Kind == categories.UsedByBudget })
	if out.Kind == categories.Spending {
		out.Tax = &categories.Tax{Deductible: i.deductible}
		if i.deductible {
			sum := dollars(i.own)
			out.Tax.Line, out.Tax.Sum = categories.TaxLine{Key: i.line, Number: i.line}, &sum
		}
	}
	return out, nil
}

func (e *example) Form(_ context.Context, id, partOfID string) (categories.Form, error) {
	defer e.lock()()
	out := categories.Form{CanEdit: true, Glyphs: slices.Clone(exampleGlyphs), TaxLines: exampleLines, Draft: categories.Draft{Kind: categories.Spending}}
	if part := e.find(partOfID); id == "" && part >= 0 {
		out.Draft.PartOfID, out.Draft.Kind = partOfID, e.items[part].side()
	}
	if id == "" {
		return out, nil
	}
	at := e.find(id)
	if at < 0 {
		return out, kernel.ErrNotFound
	}
	i := e.items[at]
	out.Draft = categories.Draft{ID: id, Stamp: i.stamp, Name: i.name, Kind: i.side(), PartOfID: i.in, Deductible: i.deductible, TaxLine: i.line, Icon: i.icon}
	out.CanAsk = i.icon == ""
	return out, nil
}

func (e *example) Choices(_ context.Context, ask categories.Ask) ([]categories.Choice, error) {
	defer e.lock()()
	kind := ask.Kind
	if at := e.find(ask.ID); ask.For == categories.Into && at >= 0 {
		kind = e.items[at].side()
	}
	var out []categories.Choice
	for _, i := range e.items {
		skip := i.id == ask.ID || ask.For == categories.PartOf && i.in == ask.ID && ask.ID != "" || ask.For == categories.Unused && !e.unused(i)
		if skip || kind != "" && kind != i.side() {
			continue
		}
		choice := categories.Choice{ID: i.id, Name: i.name, Kind: i.side(), Stamp: i.stamp}
		if part := e.find(i.in); part >= 0 {
			choice.Path = []string{e.items[part].name}
		}
		out = append(out, choice)
	}
	return out, nil
}

func (e *example) Add(_ context.Context, d categories.Draft) (kernel.Receipt, error) {
	defer e.lock()()
	return kernel.Receipt{}, e.put(item{id: d.ID}, d)
}

func (e *example) Edit(_ context.Context, d categories.Draft) (kernel.Receipt, error) {
	defer e.lock()()
	at := e.find(d.ID)
	if at < 0 {
		return kernel.Receipt{}, kernel.ErrNotFound
	}
	return kernel.Receipt{}, e.put(e.items[at], d)
}

func (*example) TryEdit(context.Context, categories.Draft) (categories.EditEffects, error) {
	return categories.EditEffects{}, nil
}

// put saves a draft over a record.
func (e *example) put(i item, d categories.Draft) error {
	if strings.TrimSpace(d.Name) == "" {
		return refused("name", categories.ProblemName)
	}
	i.name, i.kind, i.in, i.deductible, i.line, i.icon = strings.TrimSpace(d.Name), d.Kind, d.PartOfID, d.Deductible, d.TaxLine, d.Icon
	if at := e.find(i.id); at >= 0 {
		e.items[at] = i
	} else {
		e.items = append(e.items, i)
	}
	return nil
}

func (e *example) SetIcons(_ context.Context, choices []categories.IconChoice) (kernel.Receipt, error) {
	defer e.lock()()
	for _, ch := range choices {
		if ch.Icon != "" && !slices.Contains(exampleGlyphs, ch.Icon) {
			return kernel.Receipt{}, refused("icon", categories.ProblemIcon)
		}
		if at := e.find(ch.ID); at >= 0 {
			e.items[at].icon = ch.Icon
		}
	}
	return kernel.Receipt{}, nil
}

func (e *example) OfferIcons(_ context.Context, ids []string) (categories.Offer, error) {
	defer e.lock()()
	var names []string
	for _, i := range e.items {
		if i.icon != "" || len(ids) > 0 && !slices.Contains(ids, i.id) {
			continue
		}
		names = append(names, i.name)
	}
	cost := money.New(1, "USD")
	return categories.Offer{Agreed: "example", Service: "OpenAI", Through: categories.OwnKey, Cost: &cost, Lines: len(names), Names: names}, nil
}

func (e *example) ProposeIcons(_ context.Context, ids []string, _ categories.Agreed) ([]categories.IconProposal, error) {
	defer e.lock()()
	var out []categories.IconProposal
	for _, i := range e.items {
		if i.icon != "" || len(ids) > 0 && !slices.Contains(ids, i.id) {
			continue
		}
		out = append(out, categories.IconProposal{ID: i.id, Stamp: i.stamp, Name: i.name, OldIcon: exampleIcon(i), NewIcon: exampleSuggestion(i)})
	}
	return out, nil
}

func exampleIcon(i item) string {
	if i.icon != "" {
		return i.icon
	}
	if i.side() == categories.Income {
		return "other-income"
	}
	return "other"
}

func exampleSuggestion(i item) string {
	switch strings.ToLower(i.name) {
	case "food", "groceries":
		return "groceries"
	case "eating out":
		return "eating-out"
	case "gas":
		return "fuel"
	case "rent":
		return "rent"
	case "pets":
		return "pets"
	case "gifts":
		return "gifts"
	case "salary":
		return "salary"
	case "travel":
		return "travel"
	}
	return exampleIcon(i)
}

func (e *example) Merge(_ context.Context, m categories.Merge) (categories.Merged, error) {
	defer e.lock()()
	from := e.find(m.FromID)
	if from < 0 || m.Into.ID == m.FromID || (m.Into.ID == "") == (m.Into.NewName == "") {
		return categories.Merged{}, refused("into", categories.ProblemInto)
	}
	gone := e.items[from]
	if name := strings.TrimSpace(m.Into.NewName); name != "" {
		same := func(i item) bool {
			return i.id != gone.id && i.side() == gone.side() && strings.EqualFold(i.name, name)
		}
		if at := slices.IndexFunc(e.items, same); at >= 0 {
			by := e.items[at]
			return categories.Merged{}, &categories.NameInUseError{By: categories.Choice{ID: by.id, Name: by.name, Kind: by.side(), Stamp: by.stamp}}
		}
		e.items = append(e.items, item{id: m.NewID, name: name, kind: gone.kind, in: gone.in})
		m.Into.ID = m.NewID
	}
	into := &e.items[e.find(m.Into.ID)]
	into.own, into.count, into.uses = into.own+gone.own, into.count+gone.count, append(slices.Clone(into.uses), gone.uses...)
	if gone.last.After(into.last) {
		into.last = gone.last
	}
	if into.in == gone.id {
		into.in = gone.in
	}
	out := categories.Merged{ID: into.id, Name: into.name}
	e.drop(gone.id, into.id)
	return out, nil
}

// TryMerge says how much moves, and which budgets then count the same spending.
func (e *example) TryMerge(_ context.Context, m categories.Merge) (categories.Effects, error) {
	defer e.lock()()
	from, into := e.find(m.FromID), e.find(m.Into.ID)
	if from < 0 || into < 0 || from == into {
		return categories.Effects{}, nil
	}
	gone, stays := e.items[from], e.items[into]
	out := categories.Effects{From: gone.name, Into: stays.name, Transactions: gone.count}
	budget := func(i item) int {
		return slices.IndexFunc(i.uses, func(u categories.Use) bool { return u.Kind == categories.UsedByBudget })
	}
	if one, other := budget(gone), budget(stays); one >= 0 && other >= 0 {
		out.Double = []string{gone.uses[one].Name, stays.uses[other].Name}
	}
	return out, nil
}

// drop deletes a record and puts what is in it somewhere else.
func (e *example) drop(id, moveTo string) (moved []string) {
	for at := range e.items {
		if e.items[at].in == id {
			e.items[at].in = moveTo
			moved = append(moved, e.items[at].name)
		}
	}
	e.items = slices.DeleteFunc(e.items, func(i item) bool { return i.id == id })
	return moved
}

func (e *example) Remove(_ context.Context, id string, _ kernel.Stamp) (categories.Removed, error) {
	defer e.lock()()
	at := e.find(id)
	if at < 0 {
		return categories.Removed{}, kernel.ErrNotFound
	}
	return categories.Removed{MovedUp: e.drop(id, e.items[at].in)}, nil
}

func (e *example) RemoveUnused(ctx context.Context, ids []string) (kernel.Receipt, error) {
	for _, id := range ids {
		if _, err := e.Remove(ctx, id, ""); err != nil {
			return kernel.Receipt{}, err
		}
	}
	return kernel.Receipt{}, nil
}
