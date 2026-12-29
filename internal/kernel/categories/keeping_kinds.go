// SPDX-License-Identifier: MIT

package categories

import (
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// KeepKinds gives categories back the kind that they had as before, when one device turned them and what another one did
// needs the earlier kind: it spent from a category that is for income now, or counts one for spending as income. On one
// device the form refuses to turn such a category. What is in a category goes with it. When the household needs both
// kinds, nobody can say which one is right, and the category stays as it is.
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
	return nil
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
	for _, id := range ids {
		c := b.byID[id]
		if kindOf(c) == kind {
			continue
		}
		if was, there := earlier[id]; there { // the marks went with the kind
			c.Deductible, c.TaxLine, c.Need = was.Deductible, was.TaxLine, was.Need
		}
		if above, there := b.byID[c.ParentID]; id == top && there && kindOf(above) != kind {
			c.ParentID = earlier[id].ParentID
			if former, there := b.byID[c.ParentID]; !there || kindOf(former) != kind {
				c.ParentID = ""
			}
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
	budgets, err := kernel.List(b.r, kernel.Budgets)
	limits := slices.ContainsFunc(budgets, func(budget domain.Budget) bool {
		return budget.Direction != domain.DirectionSave && slices.ContainsFunc(budget.TrackedCategoryIDs(), func(id string) bool { return slices.Contains(ids, id) })
	})
	return spends == "" && !limits && !b.hasExpenses(ids), err
}
