// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/store"
)

// repairForms gives accounts and categories back what they were when one side turned them and the other side, which did
// not know that, used them as they were. It returns its changes and what these are about. The sides are as in
// repairTurned.
func repairForms(ds *store.Dataset, here, there store.Dataset, whole func() (here, there store.Dataset, err error)) ([]store.RecordChange, []PaidTwice, error) {
	changes, told, err := repairTurned(ds, here, there, whole)
	if err != nil {
		return nil, nil, err
	}
	tree, err := repairCategoryTree(ds)
	if err != nil {
		return nil, nil, err
	}
	more, err := repairKinds(ds, here, there)
	return slices.Concat(changes, tree, more), slices.Concat(told, KindsBackIn(RepairsIn(more))), err
}

// categoriesAsStored restores stored categories before store.Import broke parent cycles so
// repairCategoryTree detects the cycle and writes the repair back to the local store.
func categoriesAsStored(raw []byte, ds *store.Dataset) error {
	var stored struct {
		Categories []domain.Category `json:"categories"`
	}
	if err := json.Unmarshal(raw, &stored); err != nil {
		return fmt.Errorf("syncengine: read stored categories: %w", err)
	}
	if _, changed := categorytree.BreakCycles(stored.Categories); len(changed) > 0 {
		ds.Categories = stored.Categories
	}
	return nil
}

// repairCategoryTree breaks parent cycles and self-parents left by concurrent offline reparenting
// so every device converges to the same acyclic tree.
func repairCategoryTree(ds *store.Dataset) ([]store.RecordChange, error) {
	if _, changed := categorytree.BreakCycles(ds.Categories); len(changed) == 0 {
		return nil, nil
	}
	repaired, changes, err := inKernel(*ds, categories.RepairTree)
	if err != nil || len(changes) == 0 {
		return nil, err
	}
	ds.Categories = repaired.Categories
	newest := maxAuditEntryTime(ds.AuditEntries)
	return addRepairEntries(ds, sortedChanges(changes), func(RecordKey) time.Time { return newest })
}

// repairKinds gives a category back its kind when one side made it one for income or for spending, and the other side
// used it for the opposite. Otherwise a purchase would count as income that is missing. What the other side put into it
// is of one kind with it afterwards.
func repairKinds(ds *store.Dataset, here, there store.Dataset) ([]store.RecordChange, error) {
	now := map[string]domain.CategoryKind{}
	for _, c := range ds.Categories {
		now[c.ID] = c.Kind
	}
	var before []domain.Category
	for _, c := range slices.Concat(here.Categories, there.Categories) {
		if kind, still := now[c.ID]; still && kind != c.Kind {
			before = append(before, c)
		}
	}
	if len(before) == 0 && len(categories.Misplaced(ds.Categories)) == 0 {
		return nil, nil
	}
	repaired, changes, err := inKernel(*ds, func(tx *kernel.Tx) error { return categories.KeepKinds(tx, before) })
	if err != nil || len(changes) == 0 {
		return nil, err
	}
	ds.Categories = repaired.Categories
	newest := maxAuditEntryTime(ds.AuditEntries)
	return addRepairEntries(ds, sortedChanges(changes), func(RecordKey) time.Time { return newest })
}

// KindsBackIn finds in the entries of the history which categories repairKinds gave another kind, here or on another
// device.
func KindsBackIn(entries []auditlog.Entry) []PaidTwice {
	var out []PaidTwice
	for _, e := range entries {
		if e.Command != repairCommand {
			continue
		}
		for _, c := range e.Changes {
			if c.Table == categoryTable && !c.Added() && !c.Removed() &&
				slices.ContainsFunc(c.Fields, func(f auditlog.FieldValues) bool { return f.Key == "kind" }) {
				out = append(out, PaidTwice{Bill: c.ID, Name: c.Name, What: CategoryBack})
			}
		}
	}
	return inOrder(out)
}
