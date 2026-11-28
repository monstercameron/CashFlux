// SPDX-License-Identifier: MIT

package ui

// ExpandableWindow computes how many items to show, how many remain hidden, and
// whether a Show more / Show less toggle should be rendered for a preview-capped
// list. Pure Go so every edge case is unit-tested natively.
func ExpandableWindow(total, limit int, expanded bool) (shown, hidden int, canToggle bool) {
	if total <= 0 {
		return 0, 0, false
	}
	if limit <= 0 || total <= limit {
		return total, 0, false
	}
	if expanded {
		return total, 0, true
	}
	return limit, total - limit, true
}
