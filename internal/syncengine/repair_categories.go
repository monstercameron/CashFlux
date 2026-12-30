// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/store"
)

// categoryRevival describes categories to restore and merge edges to remove so crossed merges (A->B
// and B->A) and merges into a category deleted offline never orphan live records.
type categoryRevival struct {
	restore   []domain.Category
	dropEdges []string
	merges    map[string]string
}

func (r categoryRevival) empty() bool { return len(r.restore) == 0 && len(r.dropEdges) == 0 }

// planCategoryRevivals inspects the category merge map against currently live categories (ds),
// all known gone records (allGone), and the subset still referenced by live records (namedGone).
//
// It removes any revived survivor from namedGone so forgetting does not immediately delete it again.
func planCategoryRevivals(ds *store.Dataset, allGone, namedGone map[RecordKey]goneRecord, merges map[string]string) categoryRevival {
	out := categoryRevival{merges: maps.Clone(merges)}
	if out.merges == nil {
		out.merges = map[string]string{}
	}
	alive := make(map[string]bool, len(ds.Categories))
	for _, c := range ds.Categories {
		alive[c.ID] = true
	}
	revived := map[string]domain.Category{}
	dropped := map[string]bool{}
	catTable := kernel.Categories.Table()

	revive := func(id string) bool {
		if alive[id] {
			return true
		}
		g, ok := allGone[RecordKey{Table: catTable, ID: id}]
		if !ok || len(g.record) == 0 {
			return false
		}
		var cat domain.Category
		if json.Unmarshal(g.record, &cat) != nil || cat.ID != id {
			return false
		}
		revived[id] = cat
		alive[id] = true
		delete(namedGone, RecordKey{Table: catTable, ID: id})
		return true
	}

	dropEdge := func(id string) {
		if _, exists := out.merges[id]; exists {
			delete(out.merges, id)
			dropped[id] = true
		}
	}

	// 1. Break crossed-merge cycles deterministically (smallest ID with a recoverable record wins,
	// falling back to smallest ID if none are recoverable).
	for _, start := range slices.Sorted(maps.Keys(out.merges)) {
		if _, ok := out.merges[start]; !ok {
			continue
		}
		var order []string
		idx := map[string]int{}
		cur := start
		for cur != "" {
			if pos, seen := idx[cur]; seen {
				cycle := order[pos:]
				survivor := pickCycleSurvivor(cycle, alive, allGone, catTable)
				revive(survivor)
				dropEdge(survivor)
				break
			}
			next, ok := out.merges[cur]
			if !ok {
				break
			}
			idx[cur] = len(order)
			order = append(order, cur)
			cur = next
		}
	}

	// 2. Keep merge targets alive when a still-referenced category was merged into a category
	// that another device deleted offline as unused (or when live records already point at the
	// deleted target because the merging device moved them there).
	targets := make(map[string]bool, len(out.merges))
	for _, to := range out.merges {
		if to != "" {
			targets[to] = true
		}
	}
	for _, key := range sortedKeys(namedGone) {
		if key.Table != catTable {
			continue
		}
		if targets[key.ID] && out.merges[key.ID] == "" && !alive[key.ID] {
			if revive(key.ID) {
				continue
			}
		}
		var chain []string
		seen := map[string]bool{}
		cur := key.ID
		for cur != "" && !alive[cur] && !seen[cur] {
			seen[cur] = true
			chain = append(chain, cur)
			next := out.merges[cur]
			if next == "" {
				break
			}
			cur = next
		}
		if alive[cur] || len(chain) <= 1 {
			continue
		}
		// Walk backward from the target to the last category whose record is still known.
		for i := len(chain) - 1; i >= 0; i-- {
			if revive(chain[i]) {
				dropEdge(chain[i])
				break
			}
		}
	}

	for _, id := range slices.Sorted(maps.Keys(revived)) {
		out.restore = append(out.restore, revived[id])
	}
	out.dropEdges = slices.Sorted(maps.Keys(dropped))
	return out
}

func pickCycleSurvivor(cycle []string, alive map[string]bool, allGone map[RecordKey]goneRecord, catTable string) string {
	sorted := slices.Clone(cycle)
	slices.Sort(sorted)
	for _, id := range sorted {
		if alive[id] {
			return id
		}
	}
	for _, id := range sorted {
		if g, ok := allGone[RecordKey{Table: catTable, ID: id}]; ok && len(g.record) > 0 {
			return id
		}
	}
	return sorted[0]
}

// applyCategoryRevival restores surviving categories and drops broken merge edges from the
// persisted cashflux:category-merges map before categories.Forget runs.
func applyCategoryRevival(tx *kernel.Tx, rev categoryRevival) error {
	for _, cat := range rev.restore {
		if err := kernel.Put(tx, kernel.Categories, cat); err != nil {
			return err
		}
	}
	if len(rev.dropEdges) == 0 {
		return nil
	}
	raw, _, err := kernel.Value(tx, kernel.Values, categoryMergesKey)
	if err != nil || raw == "" {
		return err
	}
	stored := map[string]string{}
	if json.Unmarshal([]byte(raw), &stored) != nil {
		return nil
	}
	changed := false
	for _, id := range rev.dropEdges {
		if _, ok := stored[id]; ok {
			delete(stored, id)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	if len(stored) == 0 {
		return kernel.ClearValue(tx, kernel.Values, categoryMergesKey)
	}
	next, err := json.Marshal(stored)
	if err != nil {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, categoryMergesKey, string(next))
}

// keepEndedBudgetChildren adds any live subcategory whose parent was deleted offline to ended
// budgets that still track that parent (or any deleted ancestor along goneParent) or whose audit
// history shows it was expanded away during categories.remove, so a concurrent subcategory's past
// spending stays counted in the ended budget.
func keepEndedBudgetChildren(tx *kernel.Tx, entries []auditlog.Entry, deletedID string, goneParent map[string]string) error {
	cats, err := kernel.List(tx, kernel.Categories)
	if err != nil {
		return err
	}
	var children []string
	for _, c := range cats {
		if c.ParentID == deletedID && c.ID != deletedID {
			children = append(children, c.ID)
		}
	}
	if len(children) == 0 {
		return nil
	}
	slices.Sort(children)
	// Stop at a live ancestor: children reparent there, so budgets tracking it already cover them.
	var ancestors []string
	seen := map[string]bool{}
	for cur := deletedID; cur != "" && !seen[cur]; cur = goneParent[cur] {
		seen[cur] = true
		if cur != deletedID {
			if _, here, err := kernel.Get(tx, kernel.Categories, cur); err != nil {
				return err
			} else if here {
				break
			}
		}
		ancestors = append(ancestors, cur)
	}
	replaced := map[string]bool{}
	for _, anc := range ancestors {
		maps.Copy(replaced, endedBudgetsThatReplaced(entries, anc))
	}
	budgets, err := kernel.List(tx, kernel.Budgets)
	if err != nil {
		return err
	}
	for _, bud := range budgets {
		if bud.EndedOn.IsZero() {
			continue
		}
		tracks := replaced[bud.ID] || slices.ContainsFunc(ancestors, bud.TracksCategory)
		if !tracks {
			continue
		}
		tracked := slices.Clone(bud.TrackedCategoryIDs())
		changed := false
		for _, childID := range children {
			if !slices.Contains(tracked, childID) {
				tracked = append(tracked, childID)
				changed = true
			}
		}
		if !changed {
			continue
		}
		bud.CategoryIDs = tracked
		if err := kernel.Put(tx, kernel.Budgets, bud); err != nil {
			return err
		}
	}
	return nil
}

func endedBudgetsThatReplaced(entries []auditlog.Entry, catID string) map[string]bool {
	out := map[string]bool{}
	for _, e := range entries {
		if e.Whole || (e.Command != "categories.remove" && e.Command != "categories.removeUnused") {
			continue
		}
		for _, c := range e.Changes {
			if c.Table != kernel.Budgets.Table() || c.Added() || c.Removed() {
				continue
			}
			before, after := false, false
			for _, f := range c.Fields {
				switch f.Key {
				case "categoryId":
					var b, a string
					if json.Unmarshal(f.Before, &b) == nil && b == catID {
						before = true
					}
					if json.Unmarshal(f.After, &a) == nil && a == catID {
						after = true
					}
				case "categoryIds":
					var b, a []string
					if json.Unmarshal(f.Before, &b) == nil && slices.Contains(b, catID) {
						before = true
					}
					if json.Unmarshal(f.After, &a) == nil && slices.Contains(a, catID) {
						after = true
					}
				}
			}
			if before && !after {
				out[c.ID] = true
			}
		}
	}
	return out
}
