// SPDX-License-Identifier: MIT

package categorytree

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// BreakCycles returns a copy of cats with any self-referencing or cyclic ParentID cleared so the
// stored hierarchy has no loops (the lowest id in each cycle becomes a root, matching Roots),
// together with the slice of categories that changed. Dangling ParentIDs referencing missing ids
// are preserved so lossless import/export round-trips stay intact. When the tree is already
// acyclic, cats is returned unchanged and changed is nil.
func BreakCycles(cats []domain.Category) (cleaned, changed []domain.Category) {
	byID := make(map[string]bool, len(cats))
	for _, c := range cats {
		byID[c.ID] = true
	}
	roots := Roots(cats)
	for i, c := range cats {
		if c.ParentID != "" && byID[c.ParentID] && roots[c.ID] == c.ID {
			if cleaned == nil {
				cleaned = slices.Clone(cats)
			}
			cleaned[i].ParentID = ""
			changed = append(changed, cleaned[i])
		}
	}
	if cleaned == nil {
		return cats, nil
	}
	return cleaned, changed
}
