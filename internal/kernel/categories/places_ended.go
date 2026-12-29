// SPDX-License-Identifier: MIT

package categories

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/categoryids"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// budgetRecords hides ended budgets from category usage and keeps their past months intact when a
// category is deleted: a leaf keeps its id, and a parent writes its surviving subcategories in.
type budgetRecords struct{ records[domain.Budget] }

func (p budgetRecords) uses(b *books, add func([]string, Use)) error {
	all, err := kernel.List(b.r, p.from)
	if err != nil {
		return err
	}
	for _, v := range all {
		if !v.EndedOn.IsZero() {
			continue
		}
		ids, err := idsOf(b, v)
		if err != nil {
			return err
		}
		id, name := p.name(v)
		add(ids, Use{Kind: p.kind, ID: id, Name: name, Count: 1})
	}
	return nil
}

func (p budgetRecords) moves(b *books, from, to string) ([]write, error) {
	all, err := kernel.List(b.r, p.from)
	if err != nil {
		return nil, err
	}
	if to != "" {
		return movesOf(b, all, from, to, func(tx *kernel.Tx, next domain.Budget) error { return kernel.Put(tx, p.from, next) })
	}
	removedBill, err := hasRemovedBill(b, from)
	if err != nil {
		return nil, err
	}
	keepOnFrom := false
	var ancestors map[string]bool
	if removedBill {
		if ancestors, err = survivingAncestors(b, from); err != nil {
			return nil, err
		}
		if len(ancestors) > 0 {
			if keepOnFrom, err = budgetTracksDirectly(b, from); err != nil {
				return nil, err
			}
		}
	}
	var live []domain.Budget
	var out []write
	for _, v := range all {
		if v.EndedOn.IsZero() {
			if keepOnFrom && !v.TracksCategory(from) {
				if next, changed := keepAncestorBudgetRemovedBill(v, from, ancestors); changed {
					out = append(out, func(tx *kernel.Tx) error { return kernel.Put(tx, p.from, next) })
					continue
				}
			}
			live = append(live, v)
			continue
		}
		if !v.TracksCategory(from) {
			if keepOnFrom {
				if next, changed := keepAncestorBudgetRemovedBill(v, from, ancestors); changed {
					out = append(out, func(tx *kernel.Tx) error { return kernel.Put(tx, p.from, next) })
				}
			}
			continue
		}
		next, changed, err := keepEndedBudgetCategories(b, v, from, removedBill)
		if err != nil {
			return nil, err
		}
		if changed {
			out = append(out, func(tx *kernel.Tx) error { return kernel.Put(tx, p.from, next) })
		}
	}
	liveWrites, err := movesOf(b, live, from, to, func(tx *kernel.Tx, next domain.Budget) error { return kernel.Put(tx, p.from, next) })
	if err != nil {
		return nil, err
	}
	return append(out, liveWrites...), nil
}

// keepEndedBudgetCategories replaces from with its surviving subcategories in an ended budget so that
// deleting a parent category never changes any past month of that budget and Redo finds no dangling link.
// When from still owns a removed bill, from stays in the list so the bill's spread amounts remain counted.
func keepEndedBudgetCategories(b *books, v domain.Budget, from string, keepSelf bool) (domain.Budget, bool, error) {
	children, err := survivingChildren(b, from)
	if err != nil || len(children) == 0 {
		return v, false, err
	}
	var ids []string
	add := func(id string) {
		if id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	for _, id := range v.TrackedCategoryIDs() {
		if id == from {
			if keepSelf {
				add(from)
			}
			for _, child := range children {
				add(child)
			}
		} else {
			add(id)
		}
	}
	if v.CategoryID == from && !keepSelf {
		v.CategoryID = children[0]
	}
	if len(v.CategoryIDs) == 0 && len(ids) == 1 && v.CategoryID == ids[0] {
		return v, true, nil
	}
	v.CategoryIDs = ids
	return v, true, nil
}

// keepAncestorBudgetRemovedBill adds a deleted child category to any ancestor budget when a removed
// bill stays on that child (because another budget tracks the child directly).
func keepAncestorBudgetRemovedBill(v domain.Budget, from string, ancestors map[string]bool) (domain.Budget, bool) {
	tracked := v.TrackedCategoryIDs()
	if !slices.ContainsFunc(tracked, func(id string) bool { return ancestors[id] }) {
		return v, false
	}
	v.CategoryIDs = append(slices.Clone(tracked), from)
	return v, true
}

func hasRemovedBill(b *books, id string) (bool, error) {
	all, err := kernelread.RecurringWithRemoved(b.r)
	if err != nil {
		return false, err
	}
	for _, v := range all {
		if v.RemovedOn.IsZero() {
			continue
		}
		if v.CategoryID == id || slices.ContainsFunc(v.History, func(h domain.BillVersion) bool { return h.CategoryID == id }) {
			return true, nil
		}
	}
	return false, nil
}

func survivingAncestors(b *books, from string) (map[string]bool, error) {
	out := map[string]bool{}
	for p := b.parent[from]; p != ""; p = b.parent[p] {
		if _, ok, err := kernel.Get(b.r, kernel.Categories, p); err != nil {
			return nil, err
		} else if ok {
			out[p] = true
		}
	}
	return out, nil
}

// survivingChildren returns the topmost categories shown below from that still exist in b.r.
// Walking past already-deleted children keeps RemoveUnused order-independent.
func survivingChildren(b *books, from string) ([]string, error) {
	var out []string
	var walk func(id string) error
	walk = func(id string) error {
		for _, child := range b.in[id] {
			if _, ok, err := kernel.Get(b.r, kernel.Categories, child); err != nil {
				return err
			} else if ok {
				out = append(out, child)
			} else if err := walk(child); err != nil {
				return err
			}
		}
		return nil
	}
	return out, walk(from)
}

// survivingParent returns the nearest ancestor shown above from that still exists in b.r.
func survivingParent(b *books, from string) (string, error) {
	for p := b.parent[from]; p != ""; p = b.parent[p] {
		if _, ok, err := kernel.Get(b.r, kernel.Categories, p); err != nil {
			return "", err
		} else if ok {
			return p, nil
		}
	}
	return "", nil
}

func budgetTracksDirectly(b *books, id string) (bool, error) {
	all, err := kernel.List(b.r, kernel.Budgets)
	if err != nil {
		return false, err
	}
	for _, bud := range all {
		if bud.TracksCategory(id) {
			return true, nil
		}
	}
	return false, nil
}

func moveRemovedBillCategory(v domain.Recurring, from, parent string) (domain.Recurring, bool) {
	changed, cloned := false, false
	if v.CategoryID == from {
		v.CategoryID, changed = parent, true
	}
	for i := range v.History {
		if v.History[i].CategoryID != from {
			continue
		}
		if !cloned {
			v.History, cloned = slices.Clone(v.History), true
		}
		v.History[i].CategoryID, changed = parent, true
	}
	return v, changed
}

// workflowRecords also tracks workflows whose condition compares txn_category against a category's
// exact name, following renames and merges only when that name belongs to a single category.
type workflowRecords struct{ records[workflow.Workflow] }

func (p workflowRecords) uses(b *books, add func([]string, Use)) error {
	all, err := kernel.List(b.r, p.from)
	if err != nil {
		return err
	}
	for _, v := range all {
		ids, err := idsOf(b, v)
		if err != nil {
			return err
		}
		for _, name := range workflow.ConditionNames(v.Condition, "txn_category") {
			for _, c := range b.all {
				if c.Name == name && !slices.Contains(ids, c.ID) {
					ids = append(ids, c.ID)
				}
			}
		}
		id, name := p.name(v)
		add(ids, Use{Kind: p.kind, ID: id, Name: name, Count: 1})
	}
	return nil
}

func (p workflowRecords) moves(b *books, from, to string) ([]write, error) {
	all, err := kernel.List(b.r, p.from)
	if err != nil {
		return nil, err
	}
	var oldName, newName string
	if to != "" {
		fromCat, ok := b.byID[from]
		name := ""
		switch {
		case ok && uniqueCategoryName(b.all, fromCat.Name):
			name = fromCat.Name
		case !ok && b.fromName != "" && !slices.ContainsFunc(b.all, func(c domain.Category) bool { return c.Name == b.fromName }):
			name = b.fromName
		}
		if name != "" {
			if toCat, exists, err := kernel.Get(b.r, kernel.Categories, to); err != nil {
				return nil, err
			} else if exists {
				oldName, newName = name, toCat.Name
			}
		}
	}
	var out []write
	for _, v := range all {
		next, changed, err := moved(b, v, from, to)
		if err != nil {
			return nil, err
		}
		if cond, renamed := workflow.RenameCondition(next.Condition, "txn_category", oldName, newName); renamed {
			next.Condition, changed = cond, true
		}
		if changed {
			out = append(out, func(tx *kernel.Tx) error { return kernel.Put(tx, p.from, next) })
		}
	}
	return out, nil
}

func uniqueCategoryName(all []domain.Category, name string) bool {
	if name == "" {
		return false
	}
	count := 0
	for _, c := range all {
		if c.Name == name {
			count++
		}
	}
	return count == 1
}

func renameWorkflowCategoryConditions(tx *kernel.Tx, oldName, newName string) error {
	all, err := kernel.List(tx, kernel.Workflows)
	if err != nil {
		return err
	}
	for _, w := range all {
		cond, changed := workflow.RenameCondition(w.Condition, "txn_category", oldName, newName)
		if !changed {
			continue
		}
		w.Condition = cond
		if err := kernel.Put(tx, kernel.Workflows, w); err != nil {
			return err
		}
	}
	return nil
}

// pinTileCategoryFilters rewrites recorded Placement and CustomPage filters that reference oldName
// by name ("cat:<oldName>") to the stable category id ("cat:<id>") so renames and later merges
// keep those tiles linked.
func pinTileCategoryFilters(tx *kernel.Tx, oldName, id string) error {
	if err := pinIn(tx, kernel.Placements, oldName, id, recordedTile); err != nil {
		return err
	}
	return pinIn(tx, kernel.CustomPages, oldName, id, func(domain.CustomPage) bool { return true })
}

func pinIn[T any](tx *kernel.Tx, col kernel.Collection[T], oldName, id string, keep func(T) bool) error {
	all, err := kernel.List(tx, col)
	if err != nil {
		return err
	}
	for _, v := range all {
		if !keep(v) {
			continue
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("categories: read a record: %w", err)
		}
		done, err := categoryids.PinFilter(raw, oldName, id)
		if err != nil || bytes.Equal(raw, done) {
			if err != nil {
				return err
			}
			continue
		}
		var next T
		if err := json.Unmarshal(done, &next); err != nil {
			return fmt.Errorf("categories: update a filter: %w", err)
		}
		if err := kernel.Put(tx, col, next); err != nil {
			return err
		}
	}
	return nil
}
