// SPDX-License-Identifier: MIT

package recurring

import (
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// keepAmounts remembers what an item came to until a command changed it. A new amount is for what is due from
// today on: what was due before is compared with the one that held then, also when it is paid late.
func keepAmounts(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Recurring)
	if err != nil {
		return err
	}
	for _, d := range deltas {
		if d.Before == nil || d.After == nil || d.Before.Amount == d.After.Amount {
			continue
		}
		if err := keepAmount(tx, *d.Before, *d.After); err != nil {
			return err
		}
	}
	return nil
}

func keepAmount(tx *kernel.Tx, before, after domain.Recurring) error {
	today, billID := tx.Today(), bills.RecurringBill(after.ID)
	kept := after.KeepAmount(before, today.AddDate(0, 0, -1))
	if due := before.Payments(today, today); len(due) > 0 {
		// Today both held. What is paid already stays paid with the old one.
		if err := kernel.Put(tx, kernel.Recurring, after.KeepAmount(before, today)); err != nil {
			return err
		}
		payable, err := kernelread.Payable(tx, tx.Now())
		if err != nil {
			return err
		}
		done, err := payable.Settled(billID, due[0].Scheduled)
		if err != nil || done {
			return err
		}
	}
	return kernel.Put(tx, kernel.Recurring, kept)
}
