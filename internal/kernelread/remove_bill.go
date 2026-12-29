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
	if item, err = HiddenBill(tx, item, tx.Today()); err != nil {
		return err
	}
	return kernel.Put(tx, kernel.Recurring, item)
}

// HiddenBill returns a bill as it is kept for the months that are over, once somebody has removed it on a day.
func HiddenBill(r kernel.Reader, item domain.Recurring, day time.Time) (domain.Recurring, error) {
	cancelledOn, err := CancelledOn(r, item)
	if err != nil {
		return item, err
	}
	before := item
	before.CancelledOn, item.CancelledOn, item.RemovedOn = cancelledOn, cancelledOn, day
	item = item.SyncSpread(before, day)
	item.CancelledOn = time.Time{} // it is stored on its own, by the name
	return item, nil
}

// CancelledOn returns the moment at which somebody said that a stored bill was cancelled, and zero when nobody did.
func CancelledOn(r kernel.Reader, item domain.Recurring) (time.Time, error) {
	cancelled, err := kernel.List(r, kernel.Cancellations)
	if err != nil {
		return time.Time{}, err
	}
	for _, c := range cancelled {
		if strings.EqualFold(strings.TrimSpace(c.SubName), strings.TrimSpace(item.Label)) {
			return c.CancelledOn, nil
		}
	}
	return time.Time{}, nil
}

// hasPast reports whether a bill is still counted in a past month or the running month:
// it has a matched or booked payment, a transfer to its debt, or money put aside as a spread bill.
func hasPast(tx *kernel.Tx, item domain.Recurring) (bool, error) {
	today := tx.Today()
	for _, span := range item.SpreadSpans {
		if dateutil.CalendarDayUTC(span.From).Before(today) {
			return true, nil
		}
	}
	if len(item.SpreadSpans) == 0 && item.Smooths() && (item.CreatedAt.IsZero() || dateutil.CalendarDayUTC(item.CreatedAt).Before(today)) {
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
