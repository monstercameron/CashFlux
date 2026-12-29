// SPDX-License-Identifier: MIT

package recurring

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// keepAmounts remembers what an item's amount, category, and account came to until a command changed them.
// A new value applies from today on: what was due before keeps the value that held then.
func keepAmounts(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Recurring)
	if err != nil {
		return err
	}
	for _, d := range deltas {
		if d.Before == nil || d.After == nil {
			continue
		}
		if err := keepHistory(tx, *d.Before, *d.After); err != nil {
			return err
		}
	}
	return nil
}

func keepHistory(tx *kernel.Tx, before, after domain.Recurring) error {
	amountChanged := before.Amount != after.Amount
	categoryChanged := before.CategoryID != after.CategoryID
	// Clearing AccountID on a soft-removed bill (when deleting its account) is not a user move.
	accountChanged := before.AccountID != after.AccountID && after.RemovedOn.IsZero()
	if !amountChanged && !categoryChanged && !accountChanged {
		return nil
	}
	apply := func(r domain.Recurring, until time.Time) domain.Recurring {
		if amountChanged {
			r = r.KeepAmount(before, until)
		}
		if categoryChanged {
			r = r.KeepCategory(before, until)
		}
		if accountChanged {
			r = r.KeepAccount(before, until)
		}
		return r
	}
	today, billID := tx.Today(), bills.RecurringBill(after.ID)
	kept := apply(after, today.AddDate(0, 0, -1))
	if due := before.Payments(today, today); len(due) > 0 {
		// Today both held. What is paid already stays paid with the old one.
		if err := kernel.Put(tx, kernel.Recurring, apply(after, today)); err != nil {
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
