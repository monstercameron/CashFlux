// SPDX-License-Identifier: MIT

package categories

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/catname"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/plainname"
)

// merging is one category going into another. TryMerge describes it and Merge carries it out, so
// that what a person reads beforehand is what happens.
type merging struct {
	*books
	from, into domain.Category
	// isNew means that into does not exist yet, and takesPlace that it was in from.
	isNew, takesPlace bool
	// children are the names of the subcategories that move into it, and twins those it then has twice.
	children, twins []string
	// placed are the categories that get another place, into among them when it does.
	placed []domain.Category
}

func (s service) TryMerge(ctx context.Context, merge Merge) (Effects, error) {
	return query(ctx, s, func(b *books) (Effects, error) {
		if !b.exists(merge.FromID) {
			return Effects{}, nil
		}
		m, err := b.merge(merge, true)
		if err != nil {
			return Effects{}, nil // the choice is not finished; Merge says what is wrong with it
		}
		return m.effects()
	})
}

func (s service) Merge(ctx context.Context, merge Merge) (Merged, error) {
	var out Merged
	receipt, err := s.change(ctx, "merge", func(tx *kernel.Tx, b *books) error {
		if _, err := kernel.RequireStamp(tx, kernel.Categories, merge.FromID, merge.Stamp); err != nil {
			return err
		}
		m, err := b.merge(merge, false)
		if err != nil {
			return err
		}
		out.ID, out.Name = m.into.ID, m.into.Name
		return m.apply(tx)
	})
	if err != nil {
		return Merged{}, err
	}
	out.Receipt = receipt
	return out, nil
}

// merge works out what putting a category into another one does to the list, or refuses it.
// When preview is true (TryMerge), an empty NewID uses a non-colliding placeholder id.
func (b *books) merge(ask Merge, preview bool) (*merging, error) {
	m := &merging{books: b, from: b.byID[ask.FromID]}
	if (ask.Into.ID == "") == (ask.Into.NewName == "") {
		return nil, refuse("into", ProblemInto)
	}
	if ask.Into.ID != "" {
		into, ok := b.byID[ask.Into.ID]
		if !ok || into.ID == m.from.ID || kindOf(into) != kindOf(m.from) {
			return nil, refuse("into", ProblemInto)
		}
		m.into = into
	} else {
		if !utf8.ValidString(ask.Into.NewName) {
			return nil, refuse("into", ProblemName)
		}
		newID := ask.NewID
		if preview && strings.TrimSpace(newID) == "" {
			newID = "preview-new"
			for b.exists(newID) {
				newID += "-"
			}
		} else if strings.TrimSpace(newID) == "" || !utf8.ValidString(newID) {
			return nil, refuse("newId", ProblemInto)
		}
		name := plainname.Clean(strings.TrimSpace(ask.Into.NewName))
		if err := b.free(name, m.from); err != nil {
			return nil, err
		}
		// Kind, place, marks for tax, class and color are those of the one that goes.
		m.into, m.isNew = m.from, true
		m.into.ID, m.into.Name, m.into.ParentID = newID, name, b.parent[m.from.ID]
	}
	m.place()
	return m, nil
}

// free refuses a name for a new category in the place of another one.
func (b *books) free(name string, from domain.Category) error {
	if name == "" {
		return refuse("into", ProblemName)
	}
	if utf8.RuneCountInString(name) > maxNameLen {
		return refuse("into", problemNameTooLong, maxNameLen)
	}
	var same []string
	for _, id := range b.listed() {
		if c := b.byID[id]; id != from.ID && kindOf(c) == kindOf(from) && catname.EqualNames(c.Name, name) {
			same = append(same, id)
		}
	}
	switch {
	case len(same) == 1:
		by, err := b.choice(same[0])
		if err != nil {
			return err
		}
		return &NameInUseError{By: by}
	case len(same) > 1:
		return refuse("into", ProblemIntoSeveral, name)
	case b.taken(name, b.parent[from.ID], from.ID):
		return refuse("into", ProblemNameTaken, name)
	}
	return nil
}

// place moves the categories that were in the one that goes. One that only stores it, and is shown on
// its own because of its kind or a circle, stays where it is shown.
func (m *merging) place() {
	m.takesPlace = !m.isNew && slices.Contains(m.within(m.from.ID), m.into.ID)
	if m.takesPlace || !m.isNew && m.into.ParentID == m.from.ID {
		m.into.ParentID = m.parent[m.into.ID]
		if m.takesPlace {
			m.into.ParentID = m.parent[m.from.ID]
		}
		m.placed = append(m.placed, m.into)
	}
	for _, c := range m.all {
		if c.ParentID != m.from.ID || c.ID == m.into.ID || c.ID == m.from.ID {
			continue
		}
		c.ParentID = ""
		if m.parent[c.ID] == m.from.ID {
			c.ParentID = m.into.ID
			m.children = append(m.children, c.Name)
			if m.taken(c.Name, m.into.ID) {
				m.twins = append(m.twins, c.Name)
			}
		}
		m.placed = append(m.placed, c)
	}
}

// apply saves the merge.
func (m *merging) apply(tx *kernel.Tx) error {
	if m.isNew {
		if err := kernel.Create(tx, kernel.Categories, m.into); err != nil {
			return err
		}
	}
	for _, c := range m.placed {
		if err := kernel.Put(tx, kernel.Categories, c); err != nil {
			return err
		}
	}
	if err := m.drop(tx, m.from.ID, m.into.ID); err != nil {
		return err
	}
	return recordCategoryMerge(tx, m.from.ID, m.into.ID)
}

func recordCategoryMerge(tx *kernel.Tx, from, into string) error {
	raw, _, err := kernel.Value(tx, kernel.Values, kernel.MergesKey)
	if err != nil {
		return err
	}
	merges := map[string]string{}
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &merges); err != nil {
			return fmt.Errorf("categories: read category merges: %w", err)
		}
		if merges == nil {
			merges = map[string]string{}
		}
	}
	merges[from] = into
	next, err := json.Marshal(merges)
	if err != nil {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, kernel.MergesKey, string(next))
}

// drop puts to in the place of from everywhere, nothing when it is empty, and deletes from.
func (b *books) drop(tx *kernel.Tx, from, to string) error {
	writes, err := b.moves(from, to)
	if err != nil {
		return err
	}
	if err := save(tx, writes); err != nil {
		return err
	}
	_, err = kernel.Delete(tx, kernel.Categories, from)
	return err
}

func (m *merging) effects() (Effects, error) {
	used, err := m.used(m.from.ID)
	if err != nil {
		return Effects{}, err
	}
	out := Effects{
		From: m.from.Name, Into: m.into.Name, Transactions: m.rows[m.from.ID],
		Children: m.children, Twins: m.twins, TakesPlace: m.takesPlace,
		Nothing: !used && len(m.children) == 0 && !m.takesPlace,
	}
	uses, err := m.uses()
	if err != nil {
		return Effects{}, err
	}
	for _, use := range uses[m.from.ID] {
		switch use.Kind {
		case UsedByBudget:
			out.Budgets = append(out.Budgets, use.Name)
		case UsedByRules:
			out.Rules = use.Count
		default:
			out.Others = append(out.Others, use)
		}
	}
	if out.Double, err = m.double(); err != nil {
		return Effects{}, err
	}
	if out.Earlier, err = m.earlier(); err != nil {
		return Effects{}, err
	}
	out.Tax, err = m.shift(map[string]bool{m.from.ID: deducts(m.from)}, map[string]bool{m.from.ID: deducts(m.into)})
	if err != nil {
		return Effects{}, err
	}
	if len(out.Double) > 0 || len(out.Earlier) > 0 || len(out.Tax.Missing) > 0 || out.Tax.Adds != nil || out.Tax.Drops != nil {
		out.Nothing = false
	}
	return out, nil
}

func (m *merging) movedBudget(budget domain.Budget) (domain.Budget, error) {
	next, changed, err := moved(m.books, budget, m.from.ID, m.into.ID)
	if err != nil || !changed {
		return budget, err
	}
	return next, nil
}

// double returns the budgets that count the same spending after the merge and did not before.
func (m *merging) double() ([]string, error) {
	return doubleBudgets(m.books, m.after(), m.movedBudget)
}

func (m *merging) earlier() ([]EarlierBudget, error) {
	return earlierBudgets(m.books, m.after(), m.afterMergeTxns(), m.afterMergeRecurring, m.movedBudget)
}

// after returns the categories as they are after the merge.
func (m *merging) after() []domain.Category {
	placed := map[string]domain.Category{}
	for _, c := range m.placed {
		placed[c.ID] = c
	}
	var out []domain.Category
	for _, c := range m.all {
		if next, ok := placed[c.ID]; ok {
			c = next
		}
		if c.ID != m.from.ID {
			out = append(out, c)
		}
	}
	if m.isNew {
		out = append(out, m.into)
	}
	return out
}

// apart reports whether two budgets are for the spending of two different people.
func apart(a, b domain.Budget) bool {
	return a.Scope == domain.ScopeIndividual && b.Scope == domain.ScopeIndividual && a.OwnerID != b.OwnerID
}

func meet(a, b map[string]bool) bool {
	for id := range a {
		if a[id] && b[id] {
			return true
		}
	}
	return false
}
