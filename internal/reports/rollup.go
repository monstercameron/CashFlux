// SPDX-License-Identifier: MIT

package reports

import (
	"fmt"
	"sort"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// RollUpByParent re-aggregates per-category spend rows into their TOP-LEVEL
// ancestor category, so a parent like "Food" shows the combined spend of its
// sub-categories (Groceries, Dining, Coffee) instead of each appearing
// separately (L28). A category with no parent keeps its own id; an unmapped id
// (e.g. uncategorized "") also keeps itself. DeltaPct/HasDelta are recomputed
// from the rolled-up Amount/Prior. Output is sorted largest spend first, ties
// broken by id for determinism.
func RollUpByParent(rows []CategorySpend, cats []domain.Category) []CategorySpend {
	rolled, _ := RollUpByParentChecked(rows, cats)
	return rolled
}

// RollUpByParentChecked is RollUpByParent with an explicit error if an ancestor
// total cannot be represented. No partial parent totals are returned.
func RollUpByParentChecked(rows []CategorySpend, cats []domain.Category) ([]CategorySpend, error) {
	top := topLevelMap(cats)
	agg := map[string]*CategorySpend{}
	order := make([]string, 0, len(rows))
	// C238: track whether a comparison period was requested at all — if any input
	// row had a non-zero prior OR was itself a PriorZero row, a comparison ran.
	comparisonRan := false
	for _, r := range rows {
		if r.HasDelta || r.PriorZero {
			comparisonRan = true
		}
		root, ok := top[r.CategoryID]
		if !ok || root == "" {
			root = r.CategoryID
		}
		a := agg[root]
		if a == nil {
			a = &CategorySpend{CategoryID: root}
			agg[root] = a
			order = append(order, root)
		}
		var err error
		a.Amount, err = money.Add(a.Amount, r.Amount)
		if err != nil {
			return nil, fmt.Errorf("category %q current rollup: %w", root, err)
		}
		a.Prior, err = money.Add(a.Prior, r.Prior)
		if err != nil {
			return nil, fmt.Errorf("category %q prior rollup: %w", root, err)
		}
	}
	out := make([]CategorySpend, 0, len(order))
	for _, id := range order {
		a := agg[id]
		if a.Prior > 0 {
			delta, err := money.Sub(a.Amount, a.Prior)
			if err != nil {
				return nil, fmt.Errorf("category %q change: %w", id, err)
			}
			if a.DeltaPct, err = money.MulDiv(delta, 100, a.Prior, money.RoundTowardZero); err != nil {
				return nil, fmt.Errorf("category %q change: %w", id, err)
			}
			a.HasDelta = true
		} else if comparisonRan && a.Amount > 0 {
			// C238: a comparison ran but this rolled-up category had zero prior spend.
			// Flag PriorZero so the UI shows a "new" badge rather than nothing.
			a.PriorZero = true
		}
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Amount != out[j].Amount {
			return out[i].Amount > out[j].Amount
		}
		return out[i].CategoryID < out[j].CategoryID
	})
	return out, nil
}

// topLevelMap maps each category id to the id of its top-level ancestor (the
// first ancestor with no parent), following ParentID upward with a cycle guard.
func topLevelMap(cats []domain.Category) map[string]string {
	parent := make(map[string]string, len(cats))
	for _, c := range cats {
		if c.ParentID != c.ID {
			parent[c.ID] = c.ParentID
		}
	}
	top := make(map[string]string, len(cats))
	for _, c := range cats {
		id := c.ID
		seen := map[string]bool{id: true}
		for {
			p, ok := parent[id]
			if !ok || p == "" || seen[p] {
				break
			}
			id = p
			seen[id] = true
		}
		top[c.ID] = id
	}
	return top
}
