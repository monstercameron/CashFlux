// SPDX-License-Identifier: MIT

package recurring

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// A bill without a link is only guessed to pay a debt, from its amount and its name. The link is saved as
// soon as it is certain: when somebody chooses it, and when a payment of the bill went to the debt. After
// that the bill can cost what it wants.

// paysDebt checks which debt a draft says that a bill pays, and lays it over the item. A debt that has gone
// stale is only refused when it is new, like the other references.
func paysDebt(tx *kernel.Tx, problems *kernel.Problems, d Draft, item *domain.Recurring, before domain.Recurring) error {
	item.PaysAccountID, item.PaysNoDebt = d.PaysAccountID, d.PaysNoDebt && d.PaysAccountID == ""
	if d.Amount.IsPositive() {
		item.PaysAccountID, item.PaysNoDebt = "", false
	}
	if item.PaysAccountID == "" {
		return nil
	}
	debt, there, err := kernel.Get(tx, kernel.Accounts, item.PaysAccountID)
	if err != nil {
		return err
	}
	stale := item.PaysAccountID == before.PaysAccountID && item.AccountID == before.AccountID
	if (!there || !txnclassify.CanBePaidBy(debt, item.AccountID)) && !stale {
		problems.Add("pays", ProblemDebt)
	}
	return nil
}

// rememberDebt links a bill to the debt that a payment of it was booked to, unless somebody said
// already which one it pays, or that it pays none. expected is the bill as it was planned, and fromID the
// account that it was paid from. It reports whether that changed item, which it does not save.
func rememberDebt(tx *kernel.Tx, item *domain.Recurring, expected domain.Recurring, fromID string) (bool, error) {
	if item.PaysAccountID != "" || item.PaysNoDebt {
		return false, nil
	}
	accounts, err := kernel.List(tx, kernel.Accounts)
	if err != nil {
		return false, err
	}
	expected.AccountID = fromID
	debt, ok := txnclassify.DebtPaidBy(expected, accounts)
	if !ok {
		return false, nil
	}
	item.PaysAccountID = debt.ID
	return true, nil
}

// paidDebtWith links a new bill to the debt that the payment it is made from went to.
func paidDebtWith(tx *kernel.Tx, item *domain.Recurring, transactionID string) error {
	if transactionID == "" || item.PaysAccountID != "" || item.PaysNoDebt || !item.Amount.IsNegative() {
		return nil
	}
	debt, err := wentTo(tx, []string{transactionID}, item.AccountID)
	item.PaysAccountID = debt
	return err
}

// rememberDebts links the bills whose due date was just matched to a payment that went to a debt.
func rememberDebts(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.TxnLinks)
	if err != nil {
		return err
	}
	for _, d := range deltas {
		if d.After == nil {
			continue
		}
		itemID, _, ok := d.After.OccurrenceRef()
		if !ok {
			continue
		}
		item, there, err := kernel.Get(tx, kernel.Recurring, itemID)
		if err != nil {
			return err
		}
		if !there || !item.RemovedOn.IsZero() || item.PaysAccountID != "" || item.PaysNoDebt || !item.Amount.IsNegative() {
			continue
		}
		if item.PaysAccountID, err = wentTo(tx, d.After.TxnIDs, item.AccountID); err != nil {
			return err
		}
		if item.PaysAccountID == "" {
			continue
		}
		if err := kernel.Put(tx, kernel.Recurring, item); err != nil {
			return err
		}
	}
	return nil
}

// wentTo returns the debt that one of the payments was transferred to, or nothing.
func wentTo(tx *kernel.Tx, transactionIDs []string, fromID string) (string, error) {
	for _, id := range transactionIDs {
		t, there, err := kernel.Get(tx, kernel.Transactions, id)
		if err != nil {
			return "", err
		}
		if !there || !t.IsTransfer() || !t.Amount.IsNegative() {
			continue
		}
		debt, there, err := kernel.Get(tx, kernel.Accounts, t.TransferAccountID)
		if err != nil {
			return "", err
		}
		if there && txnclassify.CanBePaidBy(debt, fromID) {
			return debt.ID, nil
		}
	}
	return "", nil
}
