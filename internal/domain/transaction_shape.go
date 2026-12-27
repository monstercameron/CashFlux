// SPDX-License-Identifier: MIT

package domain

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
