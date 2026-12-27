// SPDX-License-Identifier: MIT

package kernelread

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// StillDue answers what is still to be paid of a bill as Bills and Home do. It reads the debts when it is
// asked first. now is the kernel's clock, and r has to be the one of the question that is being answered.
func StillDue(r kernel.Reader, now time.Time) budgeting.StillDue {
	var debts *Debts
	return func(bill domain.Recurring, payment domain.Payment) (money.Money, error) {
		if debts == nil {
			var err error
			if debts, err = ReadDebts(r, now); err != nil {
				return money.Money{}, err
			}
		}
		return StillDueIn(debts.Payable().Settled, debts.Payable().Rest)(bill, payment)
	}
}

// StillDueIn is StillDue for somebody who has the bills already.
func StillDueIn(settled bills.Settled, rest bills.Rest) budgeting.StillDue {
	return func(bill domain.Recurring, payment domain.Payment) (money.Money, error) {
		whole, err := bill.AmountOn(payment.Scheduled).AbsChecked()
		if err != nil {
			return money.Money{}, err
		}
		due := bills.Bill{AccountID: bills.RecurringBill(bill.ID), Name: bill.Label, Amount: whole, DueDate: payment.Day, Scheduled: payment.Scheduled}
		if done, err := settled(due.AccountID, due.Named()); err != nil || done {
			return money.Zero(whole.Currency), err
		}
		return rest(due)
	}
}
