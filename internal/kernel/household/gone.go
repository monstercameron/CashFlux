// SPDX-License-Identifier: MIT

package household

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// NameKey is the value that says what somebody who left was called, for the costs that still name them.
func NameKey(personID string) string { return leftKey + personID }

// Forget gives everything that names somebody who is gone to the heir, or to the household when heirID is
// empty. Costs and payments between people stay as they are and get the name to go with them. Removing a
// person uses it, and sync when the other device added something for a person that this one removed.
func Forget(tx *kernel.Tx, personID, heirID, name string) error {
	t, err := (&facts{r: tx, today: tx.Today()}).theirs(personID)
	if err != nil {
		return err
	}
	if err := t.pass(tx, heirID); err != nil {
		return err
	}
	if err := kernel.LetGo(tx, kernel.Members.Table(), personID, heirID); err != nil {
		return err
	}
	owes, err := inDeals(tx, personID)
	if err != nil || !owes || name == "" {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, NameKey(personID), name)
}

// inDeals reports whether a cost or a payment names somebody.
func inDeals(r kernel.Reader, personID string) (bool, error) {
	costs, err := kernel.List(r, kernel.SharedExpenses)
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(costs, func(c domain.SharedExpense) bool {
		return c.PayerID == personID || slices.ContainsFunc(c.Shares, func(s domain.SharedExpenseShare) bool { return s.MemberID == personID })
	}) {
		return true, nil
	}
	payments, err := kernel.List(r, kernel.Settlements)
	return slices.ContainsFunc(payments, func(p domain.Settlement) bool { return p.FromID == personID || p.ToID == personID }), err
}

// ForgetPayments takes payments that are gone off the costs that were split from them. The costs stay.
func ForgetPayments(tx *kernel.Tx, gone map[string]bool) (unlinked bool, err error) {
	costs, err := kernel.List(tx, kernel.SharedExpenses)
	if err != nil {
		return false, err
	}
	for _, cost := range costs {
		if cost.TransactionID == "" || !gone[cost.TransactionID] {
			continue
		}
		cost.TransactionID = ""
		if err := kernel.Put(tx, kernel.SharedExpenses, cost); err != nil {
			return unlinked, err
		}
		unlinked = true
	}
	return unlinked, nil
}
