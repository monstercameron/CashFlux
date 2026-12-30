// SPDX-License-Identifier: MIT

package accounts

import (
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// keepPayments remembers the monthly payment that a debt had until a command changed it, and what it contained.
// A new one is for the payment days from today on: those before are compared with the one that held then.
func keepPayments(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Accounts)
	if err != nil {
		return err
	}
	for _, d := range deltas {
		if d.Before == nil || d.After == nil || d.After.SamePayment(*d.Before) {
			continue
		}
		if err := keepPayment(tx, *d.Before, *d.After); err != nil {
			return err
		}
	}
	return nil
}

func keepPayment(tx *kernel.Tx, before, after domain.Account) error {
	today := tx.Today()
	kept := after.KeepPayment(before, today.AddDate(0, 0, -1))
	if before.DueDayOfMonth > 0 && bills.NextDue(before.DueDayOfMonth, today).Equal(today) {
		// Today both held. What is paid already stays paid with the old one.
		paid := after.KeepPayment(before, today)
		if err := kernel.Put(tx, kernel.Accounts, paid); err != nil {
			return err
		}
		payable, err := kernelread.Payable(tx, tx.Now())
		if err != nil {
			return err
		}
		done, err := payable.Done(paid, today)
		if err != nil || done {
			return err
		}
	}
	return kernel.Put(tx, kernel.Accounts, kept)
}
