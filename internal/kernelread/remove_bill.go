// SPDX-License-Identifier: MIT

package kernelread

import (
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// RemoveBill removes a bill, also when that is because its account goes. One that months which are over still count stays for
// them, marked as removed, and no page has it any more. Any other one is deleted.
func RemoveBill(tx *kernel.Tx, item domain.Recurring) error {
	past, err := hasPast(tx, item)
	if err != nil {
		return err
	}
	if !past {
		_, err = kernel.Delete(tx, kernel.Recurring, item.ID)
		return err
	}
	item.RemovedOn = tx.Today() // what it was until now goes into its history: see keepHistory of the area of bills
	return kernel.Put(tx, kernel.Recurring, item)
}

// hasPast reports whether a bill is still counted in a past month or the running month:
// it has a matched or booked payment, a transfer to its debt, or money put aside as a spread bill.
func hasPast(tx *kernel.Tx, item domain.Recurring) (bool, error) {
	today := tx.Today()
	if item.EverSpread() && (len(item.History) > 0 || item.CreatedAt.IsZero() || dateutil.CalendarDayUTC(item.CreatedAt).Before(today)) {
		return true, nil
	}
	links, err := kernel.List(tx, kernel.TxnLinks)
	if err != nil {
		return false, err
	}
	for _, link := range links {
		if link.Kind != domain.TxnLinkBillMatch || link.RecurringID != item.ID {
			continue
		}
		if t, exists, err := kernel.Get(tx, kernel.Transactions, link.Primary()); err != nil {
			return false, err
		} else if exists && !dateutil.CalendarDayUTC(t.Date).After(today) {
			return true, nil
		}
	}
	raw, err := MarkedPaid(tx)
	if err != nil {
		return false, err
	}
	marked, err := bills.Paid(raw)
	if err != nil {
		return false, err
	}
	prefix := bills.RecurringBill(item.ID) + "|"
	for key, at := range marked {
		if bills.Skipped(at) || !strings.HasPrefix(key, prefix) {
			continue
		}
		due, parseErr := time.Parse(dateutil.Layout, strings.TrimPrefix(key, prefix))
		if parseErr != nil {
			continue
		}
		bookingID := bills.BookingID(item.ID, due)
		for _, side := range []string{"transaction", "out"} {
			if t, exists, err := kernel.Get(tx, kernel.Transactions, transfer.RowID(bookingID, side)); err != nil {
				return false, err
			} else if exists && !dateutil.CalendarDayUTC(t.Date).After(today) {
				return true, nil
			}
		}
	}
	accounts, err := kernel.List(tx, kernel.Accounts)
	if err != nil {
		return false, err
	}
	debt, paysDebt := txnclassify.DebtPaidBy(item, accounts)
	if !paysDebt {
		return false, nil
	}
	found := false
	err = kernel.EachRef(tx, kernel.Transactions, func(t *domain.Transaction) error {
		if t.IsTransfer() && t.TransferAccountID == debt.ID && t.Amount.IsNegative() && !dateutil.CalendarDayUTC(t.Date).After(today) {
			found = true
		}
		return nil
	})
	return found, err
}
