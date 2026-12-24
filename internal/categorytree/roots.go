// SPDX-License-Identifier: MIT

package categorytree

import "github.com/monstercameron/CashFlux/internal/domain"

// Roots returns for every category the one at the top of its branch, itself when nothing is above
// it. A category that is not in the result does not exist. Of categories that stand above each other
// in a circle the one with the lowest id is the top.
func Roots(cats []domain.Category) map[string]string {
	parent := make(map[string]string, len(cats))
	for _, c := range cats {
		parent[c.ID] = c.ParentID
	}
	roots := make(map[string]string, len(cats))
	for _, c := range cats {
		path := map[string]bool{}
		id := c.ID
		for !path[id] {
			path[id] = true
			if above := parent[id]; above != "" {
				if _, exists := parent[above]; exists {
					id = above
					continue
				}
			}
			break
		}
		roots[c.ID] = top(id, parent)
	}
	return roots
}

// top returns id, or the lowest id of the circle it is in.
func top(id string, parent map[string]string) string {
	lowest := id
	for next, steps := parent[id], 0; next != "" && steps < len(parent); next, steps = parent[next], steps+1 {
		if next == id {
			return lowest
		}
		lowest = min(lowest, next)
	}
	return id
}
