// SPDX-License-Identifier: MIT

package txnclassify

import (
	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// TransferPays reports whether money that went to another account of the household is the payment of a bill,
// whatever its day and amount. When the bill is linked to a debt, that is what goes to the debt. Else it leaves the
// account of the bill, and it has the name of the bill or somebody said so with its category or its link. byName
// says that it was the name. To an account that is no debt the name alone is not enough, because that is how people
// save. accounts are those of the household by id. Bills and Budgets both ask here.
func TransferPays(r domain.Recurring, t domain.Transaction, accounts map[string]domain.Account) (pays, byName bool) {
	switch {
	case !t.IsTransfer() || !t.Amount.IsNegative() || !t.CountsInReports():
		return false, false
	case r.PaysAccountID != "":
		return t.TransferAccountID == r.PaysAccountID, false
	case r.AccountID != "" && t.AccountID != r.AccountID && t.TransferAccountID != r.AccountID && t.BillAccountID != r.AccountID:
		return false, false
	case t.BillAccountID != "" && t.BillAccountID != t.TransferAccountID && t.BillAccountID != r.AccountID:
		return false, false
	}
	byName = HasNameOf(t, r)
	said := r.CategoryID != "" && t.CategoryID == r.CategoryID ||
		t.BillAccountID != "" && (r.AccountID != "" && t.BillAccountID == r.AccountID || t.BillAccountID == t.TransferAccountID && byName)
	if to, ok := accounts[t.TransferAccountID]; ok && !to.IsLiability() && !said {
		return false, false
	}
	return byName || said, byName
}

// HasNameOf reports whether a transaction names a bill in its note, its description or its payee.
func HasNameOf(t domain.Transaction, r domain.Recurring) bool {
	return billmatch.HasName(t.Note, r.Label) || billmatch.HasName(t.Desc, r.Label) || billmatch.HasName(t.Payee, r.Label)
}
