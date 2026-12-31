// SPDX-License-Identifier: MIT

package domain

import (
	"slices"
	"strings"
)

// Filing is what became of a category that the app chose by itself.
type Filing string

// Without one, a person chose the category, or nobody did, or an earlier version did not say.
const (
	// FiledByApp means that the app chose it. When Transaction.Reviewed is set, somebody agreed since.
	FiledByApp Filing = "app"
	// FilingRefused means that somebody took it off again.
	FilingRefused Filing = "refused"
)

// NeedsCategory reports whether a transaction, or a part of it when it is split, has no category, or
// one that is gone. exists says which are there. A transfer and a balance correction need none.
func (t Transaction) NeedsCategory(exists func(categoryID string) bool) bool {
	if t.IsTransfer() || t.CorrectsBalance() {
		return false
	}
	if t.HasSplits() && t.SplitsReconcile() {
		return slices.ContainsFunc(t.Splits, func(s CategorySplit) bool { return !exists(s.CategoryID) })
	}
	return !exists(t.CategoryID)
}

// AdjustmentPrefix starts the id of the entry that makes an account match a statement. It tells
// that entry apart from one somebody typed.
const AdjustmentPrefix = "reconcile-adjust-"

// IsLegacyAdjustment reports whether t is a v1 balance or market adjustment saved with
// adjustment tags and ExcludeFromReports before BalanceCheckpointAt existed.
func (t Transaction) IsLegacyAdjustment() bool {
	return t.ExcludeFromReports && t.CategoryID == "" && !t.HasSplits() && !t.IsTransfer() && !t.MoneyBack && HasLegacyAdjustmentTag(t.Tags)
}

// CorrectsBalance reports whether a transaction only makes a balance right: somebody said what it is, or
// the account was made to match its statement. Nobody is asked for its category.
func (t Transaction) CorrectsBalance() bool {
	return t.IsBalanceCheckpoint() || strings.HasPrefix(t.ID, AdjustmentPrefix) || t.IsLegacyAdjustment()
}

// OnlyCorrects reports whether a transaction corrects a balance and is no spending and no income. The entry that makes
// an account match its statement is that until somebody says what it was: with a category, or as money back.
func (t Transaction) OnlyCorrects() bool {
	return t.IsBalanceCheckpoint() || t.CorrectsBalance() && t.CategoryID == "" && !t.HasSplits() && !t.MoneyBack && !t.IsTransfer()
}
