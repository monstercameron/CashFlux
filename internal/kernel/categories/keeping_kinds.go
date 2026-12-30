// SPDX-License-Identifier: MIT

package categories

import (
	"cmp"
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// KeepKinds gives categories back the kind that they had as before, when one device turned them and what another one did
// needs the earlier kind: it spent from a category that is for income now, or counts one for spending as income. On one
// device the form refuses to turn such a category. What is in a category goes with it. When the household needs both
// kinds, nobody can say which one is right, and the category stays as it is.
//
// Then what somebody put into a category that another device turned gets the kind of that category, or a place of its own
// when it needs the other kind. formal/sync/Kinds.tla has the rule.
func KeepKinds(tx *kernel.Tx, before []domain.Category) error {
	b, err := load(tx, tx.Today())
	if err != nil {
		return err
	}
	earlier := map[string]domain.Category{}
	for _, was := range before {
		if now, there := b.byID[was.ID]; there && kindOf(now) != kindOf(was) {
			earlier[was.ID] = was
		}
	}
	seen := map[string]bool{}
	for _, id := range slices.Sorted(maps.Keys(earlier)) {
		top := b.topOf(id, earlier)
		if seen[top] {
			continue
		}
		seen[top] = true
		if err := b.keepKind(tx, top, earlier); err != nil {
			return err
		}
	}
	return settleInside(tx, earlier)
}

// settleInside ends when each category is of the kind of the one that it is in. The order is that of the ids, so that
// every device comes to the same.
func settleInside(tx *kernel.Tx, earlier map[string]domain.Category) error {
	for {
		b, err := load(tx, tx.Today())
		if err != nil {
			return err
		}
		found := Misplaced(b.all)
		if len(found) == 0 {
			return nil
		}
		c := slices.MinFunc(found, func(x, y domain.Category) int { return cmp.Compare(x.ID, y.ID) })
		kind := kindOf(b.byID[c.ParentID])
		ids := slices.Sorted(maps.Keys(categorytree.DescendantsOfAll(b.all, []string{c.ID})))
		if fits, err := b.fits(ids, kind); err != nil {
			return err
		} else if fits {
			err = b.turnTo(tx, ids, kind, earlier)
		} else {
			c.ParentID = ""
			err = kernel.Put(tx, kernel.Categories, c)
		}
		if err != nil {
			return err
		}
	}
}

// RepairTree clears any self-referencing or cyclic ParentID in the household's categories
// deterministically so every device converges to the same acyclic tree matching categorytree.Roots.
func RepairTree(tx *kernel.Tx) error {
	all, err := kernel.List(tx, kernel.Categories)
	if err != nil {
		return err
	}
	_, changed := categorytree.BreakCycles(all)
	for _, c := range changed {
		if err := kernel.Put(tx, kernel.Categories, c); err != nil {
			return err
		}
	}
	return nil
}

// Misplaced returns the categories that are of another kind than the one that they are in. No form makes one.
func Misplaced(all []domain.Category) []domain.Category {
	kinds := map[string]Kind{}
	for _, c := range all {
		kinds[c.ID] = kindOf(c)
	}
	var out []domain.Category
	for _, c := range all {
		if above, there := kinds[c.ParentID]; there && above != kindOf(c) {
			out = append(out, c)
		}
	}
	return out
}

// topOf returns the outermost category around id that was turned as well.
func (b *books) topOf(id string, turned map[string]domain.Category) string {
	for passed := map[string]bool{}; !passed[id]; {
		passed[id] = true
		if _, too := turned[b.byID[id].ParentID]; too {
			id = b.byID[id].ParentID
		}
	}
	return id
}

// keepKind gives a category and everything in it the kind that it had in earlier, if what names them needs that.
func (b *books) keepKind(tx *kernel.Tx, top string, earlier map[string]domain.Category) error {
	ids := slices.Sorted(maps.Keys(categorytree.DescendantsOfAll(b.all, []string{top})))
	kind := kindOf(earlier[top])
	if fits, err := b.fits(ids, kindOf(b.byID[top])); err != nil || fits {
		return err
	}
	if fits, err := b.fits(ids, kind); err != nil || !fits {
		return err
	}
	if c := b.byID[top]; b.isOther(c.ParentID, kind) {
		if c.ParentID = earlier[top].ParentID; b.byID[c.ParentID].ID == "" || b.isOther(c.ParentID, kind) {
			c.ParentID = ""
		}
		b.byID[top] = c
	}
	return b.turnTo(tx, ids, kind, earlier)
}

// isOther reports whether a category is there and of another kind.
func (b *books) isOther(id string, kind Kind) bool {
	c, there := b.byID[id]
	return there && kindOf(c) != kind
}

// turnTo gives categories a kind, with the marks that they had in earlier.
func (b *books) turnTo(tx *kernel.Tx, ids []string, kind Kind, earlier map[string]domain.Category) error {
	for _, id := range ids {
		c := b.byID[id]
		if kindOf(c) == kind {
			continue
		}
		if was, there := earlier[id]; there { // the marks went with the kind
			c.Deductible, c.TaxLine, c.Need = was.Deductible, was.TaxLine, was.Need
		}
		if err := kernel.Put(tx, kernel.Categories, turned(c, kind)); err != nil {
			return err
		}
	}
	return nil
}

// fits reports whether everything that names one of the categories goes together with a kind, by the rules of kinds.
func (b *books) fits(ids []string, kind Kind) (bool, error) {
	spends, source, err := b.reliesOn(ids)
	if err != nil {
		return false, err
	}
	if kind == Spending {
		return !source, nil
	}
	budgets, err := kernelread.LiveBudgets(b.r)
	limits := slices.ContainsFunc(budgets, func(budget domain.Budget) bool {
		return budget.Direction != domain.DirectionSave && slices.ContainsFunc(budget.TrackedCategoryIDs(), func(id string) bool { return slices.Contains(ids, id) })
	})
	return spends == "" && !limits && !b.hasExpenses(ids), err
}
