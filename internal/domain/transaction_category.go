// SPDX-License-Identifier: MIT

package domain

import (
	"slices"
	"strings"
)

// NeedsCategory reports whether a transaction, or a part of it when it is split, has no category, or
// one that is gone. exists says which are there. A transfer and a balance correction need none.
func (t Transaction) NeedsCategory(exists func(categoryID string) bool) bool {
	if t.IsTransfer() || t.CorrectsBalance() {
		return false
	}
	if t.HasSplits() {
		return slices.ContainsFunc(t.Splits, func(s CategorySplit) bool { return !exists(s.CategoryID) })
	}
	return !exists(t.CategoryID)
}

// AdjustmentPrefix starts the id of the entry that makes an account match a statement. It tells
// that entry apart from one somebody typed.
const AdjustmentPrefix = "reconcile-adjust-"

// CorrectsBalance reports whether a transaction only makes a balance right: somebody said what it is, or
// the account was made to match its statement. Nobody is asked for its category.
func (t Transaction) CorrectsBalance() bool {
	return t.IsBalanceCheckpoint() || strings.HasPrefix(t.ID, AdjustmentPrefix)
}
