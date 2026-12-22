// SPDX-License-Identifier: MIT

package domain

import "slices"

// NeedsCategory reports whether a transaction, or a part of it when it is split, has no category, or
// one that is gone. exists says which are there. A transfer and a balance correction need none.
func (t Transaction) NeedsCategory(exists func(categoryID string) bool) bool {
	if t.IsTransfer() || t.IsBalanceCheckpoint() {
		return false
	}
	if t.HasSplits() {
		return slices.ContainsFunc(t.Splits, func(s CategorySplit) bool { return !exists(s.CategoryID) })
	}
	return !exists(t.CategoryID)
}
