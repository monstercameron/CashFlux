// SPDX-License-Identifier: MIT

package bills

import (
	"cmp"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// Whose returns the account that says whose a payment is: the one it is paid from, or the debt that it pays
// when it names none. A payment with neither is the household's, and the answer is empty.
func Whose(fromID, debtID string) string { return cmp.Or(fromID, debtID) }

// View knows which bills and other repeating payments belong to the view of some accounts, such as those
// of one member.
type View struct {
	inView func(accountID string) bool
	// from and debt are the accounts that an item is paid from, and the debts that it pays.
	from, debt map[string]string
}

// ViewOf returns the view of some accounts. accounts and items have to be all of the household's: a bill
// of somebody's own debt is only recognised by the debt that it pays. A nil inView holds everything.
func ViewOf(accounts []domain.Account, items []domain.Recurring, inView func(accountID string) bool) View {
	v := View{inView: inView}
	if inView == nil {
		return v
	}
	v.from, v.debt = make(map[string]string, len(items)), make(map[string]string, len(items))
	for _, item := range items {
		if _, known := domain.AccountByID(accounts, item.AccountID); known {
			v.from[item.ID] = item.AccountID // one that is gone says as little as none
		}
		if debt, ok := txnclassify.DebtPaidBy(item, accounts); ok {
			v.debt[item.ID] = debt.ID
		}
	}
	return v
}

// Item reports whether a repeating payment is in the view.
func (v View) Item(id string) bool { return v.has(Whose(v.from[id], v.debt[id])) }

// Bill reports whether a bill is in the view, that of a repeating payment or the payment of a debt itself.
// A bill that took the place of a debt's payment (see DedupeObligations) pays that debt.
func (v View) Bill(bill Bill) bool {
	if id, ok := RecurringIDFromAccount(bill.AccountID); ok {
		return v.has(Whose(v.from[id], cmp.Or(bill.AnchorAccountID, v.debt[id])))
	}
	return v.has(bill.AccountID)
}

// Of returns the bills that are in the view.
func (v View) Of(list []Bill) []Bill {
	if v.inView == nil {
		return list
	}
	return slices.DeleteFunc(slices.Clone(list), func(bill Bill) bool { return !v.Bill(bill) })
}

func (v View) has(accountID string) bool {
	return v.inView == nil || accountID == "" || v.inView(accountID)
}
