// SPDX-License-Identifier: MIT

package categories

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/catname"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// books are the categories of a household, how they nest, and its transactions.
type books struct {
	r     kernel.Reader
	today time.Time
	// all is in the order of the names.
	all  []domain.Category
	byID map[string]domain.Category
	// parent has the category that each one is shown in, and is empty for one on its own. It is not
	// always the one that is stored: that can be gone, of the other kind, or in a circle.
	parent map[string]string
	// in has what is shown in each category, and under "" those on their own, by name.
	in           map[string][]string
	hasChild     map[string]bool
	transactions []domain.Transaction
	// rows counts the transactions of any day that name a category, also in a line only.
	rows map[string]int
	// known are the uses of all categories, once somebody asked.
	known map[string][]Use
	// stamps are those of all categories, once readStamps has run.
	stamps map[string]kernel.Stamp
}

func load(r kernel.Reader, today time.Time) (*books, error) {
	b := &books{r: r, today: today, rows: map[string]int{}}
	all, err := kernel.List(r, kernel.Categories)
	if err != nil {
		return nil, err
	}
	b.nest(all)
	if b.transactions, err = kernel.List(r, kernel.Transactions); err != nil {
		return nil, err
	}
	b.countRows()
	return b, nil
}

func (b *books) countRows() {
	for i := range b.transactions {
		t := &b.transactions[i]
		if len(t.Splits) == 0 {
			if t.CategoryID != "" {
				b.rows[t.CategoryID]++
			}
			continue
		}
		for _, id := range named(*t) {
			b.rows[id]++
		}
	}
}

// readStamps reads the stamps of all categories at once, for an answer with many of them.
func (b *books) readStamps() error {
	ids := make([]string, len(b.all))
	for i := range b.all {
		ids[i] = b.all[i].ID
	}
	var err error
	b.stamps, err = kernel.StampsOf(b.r, kernel.Categories, ids)
	return err
}

func (b *books) stampOf(id string) (kernel.Stamp, error) {
	if stamp, ok := b.stamps[id]; ok {
		return stamp, nil
	}
	return kernel.StampOf(b.r, kernel.Categories, id)
}

// nest puts every category where it is shown.
func (b *books) nest(all []domain.Category) {
	b.all = slices.Clone(all)
	slices.SortFunc(b.all, func(x, y domain.Category) int { return inOrder(x.Name, y.Name, x.ID, y.ID) })
	b.byID, b.parent, b.in, b.hasChild = make(map[string]domain.Category, len(b.all)), make(map[string]string, len(b.all)), make(map[string][]string), make(map[string]bool)
	for _, c := range b.all {
		b.byID[c.ID] = c
	}
	// Detect nodes that reach a cycle in O(N) using 3-color DFS state: 1=visiting, 2=safe, 3=in/reaches cycle.
	state := make(map[string]uint8, len(b.all))
	var visit func(id string) uint8
	visit = func(id string) uint8 {
		if st := state[id]; st != 0 {
			return st
		}
		c, ok := b.byID[id]
		if !ok || c.ParentID == "" {
			state[id] = 2
			return 2
		}
		state[id] = 1
		if c.ParentID == id {
			state[id] = 3
			return 3
		}
		if state[c.ParentID] == 1 {
			state[id] = 3
			return 3
		}
		if _, ok := b.byID[c.ParentID]; ok && visit(c.ParentID) == 3 {
			// Only cycles involving the node itself break nesting in the original circles() check.
			seen := map[string]bool{id: true}
			cur := c.ParentID
			for cur != "" && !seen[cur] {
				seen[cur] = true
				cur = b.byID[cur].ParentID
			}
			if cur == id {
				state[id] = 3
				return 3
			}
		}
		state[id] = 2
		return 2
	}
	for _, c := range b.all {
		if c.ParentID != "" && c.ParentID != c.ID {
			b.hasChild[c.ParentID] = true
		}
		if above, ok := b.byID[c.ParentID]; ok && kindOf(above) == kindOf(c) && visit(c.ID) != 3 {
			b.parent[c.ID] = above.ID
		}
		b.in[b.parent[c.ID]] = append(b.in[b.parent[c.ID]], c.ID)
	}
}

// inOrder compares two things by name, and by id when the names are the same.
func inOrder(name, other, id, otherID string) int {
	switch {
	case catname.Less(name, other):
		return -1
	case catname.Less(other, name):
		return 1
	}
	return strings.Compare(id, otherID)
}

func kindOf(c domain.Category) Kind {
	if c.Kind == domain.KindIncome {
		return Income
	}
	return Spending
}

// named returns the categories a transaction names, each once.
func named(t domain.Transaction) []string {
	var out []string
	add := func(id string) {
		if id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	add(t.CategoryID)
	for _, line := range t.Splits {
		add(line.CategoryID)
	}
	return out
}

func (b *books) exists(id string) bool { _, ok := b.byID[id]; return ok }

// above returns what a category is in, from the nearest one outwards.
func (b *books) above(id string) []string {
	var out []string
	for at := b.parent[id]; at != ""; at = b.parent[at] {
		out = append(out, at)
	}
	return out
}

// within returns a category and everything in it, in the order of the lists.
func (b *books) within(id string) []string {
	out := []string{id}
	for _, child := range b.in[id] {
		out = append(out, b.within(child)...)
	}
	return out
}

// listed returns every category in the order of the lists: spending first, and each one before what
// is in it.
func (b *books) listed() []string {
	var out []string
	for _, kind := range []Kind{Spending, Income} {
		for _, id := range b.in[""] {
			if kindOf(b.byID[id]) == kind {
				out = append(out, b.within(id)...)
			}
		}
	}
	return out
}

func (b *books) names(ids []string) []string {
	var out []string
	for _, id := range ids {
		out = append(out, b.byID[id].Name)
	}
	return out
}

// holds reports whether another category stores this one as what it is part of, wherever it is shown.
func (b *books) holds(id string) bool {
	return b.hasChild[id]
}

func (b *books) used(id string) (bool, error) {
	uses, err := b.uses()
	return b.rows[id] > 0 || len(uses[id]) > 0, err
}

func (b *books) unused(id string) (bool, error) {
	used, err := b.used(id)
	return !used && !b.holds(id), err
}

func (b *books) choice(id string) (Choice, error) {
	c := b.byID[id]
	stamp, err := b.stampOf(id)
	path := b.names(b.above(id))
	slices.Reverse(path)
	return Choice{ID: id, Name: c.Name, Kind: kindOf(c), Path: path, Stamp: stamp}, err
}

func (b *books) choices(ask Ask) ([]Choice, error) {
	var leave []string
	kind := ask.Kind
	switch ask.For {
	case PartOf:
		if ask.ID != "" {
			leave = b.within(ask.ID)
		}
	case Into:
		leave, kind = []string{ask.ID}, kindOf(b.byID[ask.ID])
	default:
		kind = ""
	}
	var out []Choice
	for _, id := range b.listed() {
		if slices.Contains(leave, id) || kind != "" && kindOf(b.byID[id]) != kind {
			continue
		}
		if ask.For == Unused {
			if unused, err := b.unused(id); err != nil {
				return nil, err
			} else if !unused {
				continue
			}
		}
		choice, err := b.choice(id)
		if err != nil {
			return nil, err
		}
		out = append(out, choice)
	}
	return out, nil
}

// twins returns pairs of the same name, place and kind. The one with fewer transactions goes.
func (b *books) twins() []Twin {
	const most = 3
	var out []Twin
	same := b.same()
	for _, id := range b.listed() {
		ids := same[b.placed(id)]
		if len(ids) == 0 || len(out) == most {
			continue
		}
		into := slices.MaxFunc(ids, func(x, y string) int { return cmp.Compare(b.rows[x], b.rows[y]) })
		if id != into {
			out = append(out, Twin{ID: id, IntoID: into, Name: b.byID[into].Name, Parent: b.byID[b.parent[id]].Name})
		}
	}
	return out
}

func (b *books) placed(id string) placed {
	c := b.byID[id]
	return placed{kindOf(c), b.parent[id], strings.ToLower(catname.Normalize(c.Name))}
}
