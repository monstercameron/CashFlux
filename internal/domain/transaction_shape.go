// SPDX-License-Identifier: MIT

package domain

import "slices"

// JoinTransfer marks t as one side of a transfer to otherAccountID in groupID, clearing every
// payment-only field so a transfer side never carries a category, splits, money-back mark, bill
// account, or subscription name.
func (t *Transaction) JoinTransfer(otherAccountID, groupID string) {
	t.TransferAccountID = otherAccountID
	t.TransferGroupID = groupID
	t.ClearTransferExtras()
}

// ClearTransferExtras removes fields that a transfer side must never carry: category, splits,
// money-back mark, bill account, and subscription name.
func (t *Transaction) ClearTransferExtras() {
	t.CategoryID = ""
	t.Splits = nil
	t.MoneyBack = false
	t.BillAccountID = ""
	t.SubscriptionName = ""
}

// HasTransferExtras reports whether a transfer side still carries a category, splits, money-back
// mark, bill account, or subscription name.
func (t Transaction) HasTransferExtras() bool {
	return t.IsTransfer() && (t.CategoryID != "" || len(t.Splits) > 0 || t.MoneyBack || t.BillAccountID != "" || t.SubscriptionName != "")
}

// SetSplits sets the category breakdown of t and clears its single CategoryID when splits are
// present, so a split payment never carries a stale category of its own.
func (t *Transaction) SetSplits(splits []CategorySplit) {
	t.Splits = splits
	if len(splits) > 0 {
		t.CategoryID = ""
	}
}

// SetCategory sets the single category of t and clears any splits.
func (t *Transaction) SetCategory(categoryID string) {
	t.CategoryID = categoryID
	t.Splits = nil
}

// HasStaleSplitCategory reports whether a split payment also carries a CategoryID of its own.
func (t Transaction) HasStaleSplitCategory() bool {
	return t.HasSplits() && t.CategoryID != ""
}

// CategoryFits reports whether a category of kind fits a payment with direction comesIn and
// money-back mark moneyBack. Money leaving (!comesIn) and money back (moneyBack) never take an
// income category; incoming money that is not money back may take either kind (for refunds or
// reimbursements).
func CategoryFits(kind CategoryKind, comesIn, moneyBack bool) bool {
	return !((!comesIn || moneyBack) && kind == KindIncome)
}

// CategoryFits reports whether a category of kind fits t's direction and money-back mark.
func (t Transaction) CategoryFits(kind CategoryKind) bool {
	return CategoryFits(kind, t.Amount.IsPositive(), t.IsMoneyBack())
}

// TakesCategory reports whether t can have a category at all. A transfer between own accounts and a
// correction of a balance have none.
func (t Transaction) TakesCategory() bool { return !t.IsTransfer() && !t.IsBalanceCheckpoint() }

// CategoryKinds are the kinds of category that are offered for t, by a page and by the assistant: income
// for what came in, and spending for what went out or is marked as money back. What came in and is linked
// with its purchase, see IsRefund, can be either. A person who fills in the whole form can choose more,
// see CategoryFits.
func (t Transaction) CategoryKinds(refund bool) []CategoryKind {
	switch {
	case !t.Amount.IsPositive() || t.IsMoneyBack():
		return []CategoryKind{KindExpense}
	case refund:
		return []CategoryKind{KindIncome, KindExpense}
	}
	return []CategoryKind{KindIncome}
}

// DropUnfit takes every category off t, whole and line by line, that does not fit its direction and
// money-back mark, and returns those, each once. A command that changes the direction of an entry without
// asking anybody calls it. kindOf reports what a category is for, and false for one that is not there.
func (t *Transaction) DropUnfit(kindOf func(categoryID string) (CategoryKind, bool)) []string {
	if t.IsTransfer() {
		return nil
	}
	var out []string
	fit := func(id string) string {
		kind, there := kindOf(id)
		if !there || t.CategoryFits(kind) {
			return id
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
		return ""
	}
	t.CategoryID = fit(t.CategoryID)
	t.Splits = slices.Clone(t.Splits)
	for i := range t.Splits {
		t.Splits[i].CategoryID = fit(t.Splits[i].CategoryID)
	}
	return out
}

// HasMisplacedMoneyBack reports whether a non-transfer entry carries MoneyBack=true even though
// it is outgoing, zero, or a balance checkpoint.
func (t Transaction) HasMisplacedMoneyBack() bool {
	return t.MoneyBack && !t.IsTransfer() && (t.IsBalanceCheckpoint() || !t.Amount.IsPositive())
}
