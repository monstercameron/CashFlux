// SPDX-License-Identifier: MIT

package household

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Reactions returns the consequences this area adds to other areas' commands.
func Reactions() []kernel.Hook {
	return []kernel.Hook{
		{Name: "household.splitPayment", Tables: []string{kernel.Transactions.Table()}, Run: followSplitPayments},
	}
}

// Invariants returns the rules every command must leave intact.
func Invariants() []kernel.Hook {
	return []kernel.Hook{
		{Name: "household.oneSplitPerTransaction", Tables: []string{kernel.SharedExpenses.Table()}, Run: oneSplitPerTransaction},
	}
}

// followSplitPayments keeps shared costs consistent when a linked payment is deleted or edited.
// Deleting a payment unlinks its shared cost (so settled debts are not silently rewritten) and tells
// the person; editing its amount, currency, day, or transfer status leaves the shared cost as saved
// and tells the person to update it on Household if needed.
func followSplitPayments(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	deleted := make(map[string]bool)
	changed := make(map[string]bool)
	for _, d := range deltas {
		switch {
		case d.Before == nil:
		case d.After == nil:
			deleted[d.ID] = true
		case paymentAffectsSplit(*d.Before, *d.After):
			changed[d.ID] = true
		}
	}
	if len(deleted)+len(changed) == 0 {
		return nil
	}
	costs, err := kernel.List(tx, kernel.SharedExpenses)
	if err != nil {
		return err
	}
	var notifiedDeleted, notifiedChanged bool
	for _, cost := range costs {
		if cost.TransactionID == "" {
			continue
		}
		switch {
		case deleted[cost.TransactionID]:
			cost.TransactionID = ""
			if err := kernel.Put(tx, kernel.SharedExpenses, cost); err != nil {
				return err
			}
			if !notifiedDeleted {
				tx.Notify(NoticePaymentDeleted)
				notifiedDeleted = true
			}
		case changed[cost.TransactionID]:
			if !notifiedChanged {
				tx.Notify(NoticePaymentChanged)
				notifiedChanged = true
			}
		}
	}
	return nil
}

func paymentAffectsSplit(before, after domain.Transaction) bool {
	return before.Amount != after.Amount ||
		!dateutil.CalendarDayUTC(before.Date).Equal(dateutil.CalendarDayUTC(after.Date)) ||
		before.IsTransfer() != after.IsTransfer()
}

// oneSplitPerTransaction refuses any command that links a second shared cost to a payment. Two devices
// can each have split the same one before they synced. Those costs can still be edited, so that
// somebody can put it right.
func oneSplitPerTransaction(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.SharedExpenses)
	if err != nil {
		return err
	}
	var touched []domain.SharedExpense
	for _, d := range deltas {
		if d.After != nil && d.After.TransactionID != "" && (d.Before == nil || d.Before.TransactionID != d.After.TransactionID) {
			touched = append(touched, *d.After)
		}
	}
	if len(touched) == 0 {
		return nil
	}
	costs, err := kernel.List(tx, kernel.SharedExpenses)
	if err != nil {
		return err
	}
	for _, next := range touched {
		for _, other := range costs {
			if other.ID != next.ID && other.TransactionID == next.TransactionID {
				return fmt.Errorf("%w: transaction %q is already split by %q", kernel.ErrConflict, next.TransactionID, other.ID)
			}
		}
	}
	return nil
}
