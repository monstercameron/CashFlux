// SPDX-License-Identifier: MIT

package domain

import (
	"slices"
	"time"
)

// The ids of these links follow from what they tie together, so making the same link twice, or on
// two devices, gives one record.

// BillLinkPrefix is how the id of every BillLink begins.
const BillLinkPrefix = "billmatch-"

// BillLink says that a transaction pays a due date of a bill.
func BillLink(recurringID string, due time.Time, transactionID string, now time.Time) TxnLink {
	return TxnLink{ID: BillLinkPrefix + OccurrenceKey(recurringID, due), Kind: TxnLinkBillMatch,
		TxnIDs: []string{transactionID}, RecurringID: recurringID, OccurrenceDate: due, CreatedAt: now}
}

// Rivals reports whether two links cannot stand together: a due date has one payment, and a payment is the
// one of a single due date.
func (l TxnLink) Rivals(other TxnLink) bool {
	bill, due, ok := l.OccurrenceRef()
	theirs, on, also := other.OccurrenceRef()
	return ok && also && (l.Primary() == other.Primary() || OccurrenceKey(bill, due) == OccurrenceKey(theirs, on))
}

// Claims names what only one link of its kind may have: the due date and the payment of a match, and each
// payment of a purchase. Links that share none can stand together.
func (l TxnLink) Claims() []string {
	var out []string
	if bill, due, ok := l.OccurrenceRef(); ok {
		return append(out, "due "+OccurrenceKey(bill, due), "match "+l.Primary())
	}
	if l.Kind == TxnLinkOrderGroup {
		for _, id := range l.TxnIDs {
			out = append(out, "group "+id)
		}
	}
	return out
}

// EventLink says that a transaction belongs to an event.
func EventLink(eventID, transactionID string, now time.Time) TxnLink {
	return TxnLink{ID: "event-" + eventID + "-" + transactionID, Kind: TxnLinkEventTxn,
		TxnIDs: []string{transactionID}, EventID: eventID, CreatedAt: now}
}

// NotInEventLink says that a transaction on the days of an event does not belong to it.
func NotInEventLink(eventID, transactionID string, now time.Time) TxnLink {
	return TxnLink{ID: "notevent-" + eventID + "-" + transactionID, Kind: TxnLinkNotInEvent,
		TxnIDs: []string{transactionID}, EventID: eventID, CreatedAt: now}
}

// RefundLink says that money came back for a purchase.
func RefundLink(purchaseID, refundID string, now time.Time) TxnLink {
	return TxnLink{ID: "refund-" + refundID, Kind: TxnLinkRefundPair, TxnIDs: []string{purchaseID, refundID}, CreatedAt: now}
}

// IsRefund reports whether a transaction is money back that one of links joins with its purchase.
func IsRefund(links []TxnLink, transactionID string) bool {
	return transactionID != "" && slices.ContainsFunc(links, func(l TxnLink) bool {
		return l.Kind == TxnLinkRefundPair && len(l.TxnIDs) == 2 && l.TxnIDs[1] == transactionID
	})
}
