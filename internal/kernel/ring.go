// SPDX-License-Identifier: MIT

package kernel

import "slices"

// Ring returns the records that stand below each other when one stands below itself, beginning with it, and nil
// when it does not. above returns the id of what a record is part of, or "". It is the one rule for everything
// that forms a tree: categories, and to-dos with their steps.
func Ring(id string, above func(id string) string) []string {
	path := []string{id}
	for next := above(id); next != ""; next = above(next) {
		if next == id {
			return path
		}
		if slices.Contains(path, next) {
			return nil // it leads to a ring that it is not part of
		}
		path = append(path, next)
	}
	return nil
}
