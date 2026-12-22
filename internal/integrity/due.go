// SPDX-License-Identifier: MIT

package integrity

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// occurrence is one due date of a recurring item.
type occurrence struct {
	itemID string
	due    time.Time
}

// checkDueDates finds due dates with two payments and payments that settle two due dates. A payment is
// what the app booked, which it finds by the id that follows from the due date, or a transaction that
// was matched. The two sides of a transfer are one payment.
func (b books) checkDueDates() []Finding {
	rows := make(map[string]domain.Transaction, len(b.Transactions))
	for _, t := range b.Transactions {
		rows[t.ID] = t
	}
	payments := map[occurrence]map[string]domain.Transaction{}
	settles := map[string]map[occurrence]bool{}
	pay := func(of occurrence, id string) {
		t, exists := rows[id]
		if !exists {
			return
		}
		key := cmp.Or(t.TransferGroupID, t.ID)
		if payments[of] == nil {
			payments[of] = map[string]domain.Transaction{}
		}
		if _, there := payments[of][key]; !there {
			payments[of][key] = t
		}
		if settles[key] == nil {
			settles[key] = map[occurrence]bool{}
		}
		settles[key][of] = true
	}
	for key := range b.Paid {
		if of, ok := readOccurrence(key); ok {
			booking := bills.BookingID(of.itemID, of.due)
			pay(of, transfer.RowID(booking, "transaction"))
			pay(of, transfer.RowID(booking, "out"))
			pay(of, transfer.RowID(booking, "in"))
		}
	}
	for _, link := range b.Links {
		if itemID, due, ok := link.OccurrenceRef(); ok {
			for _, id := range link.TxnIDs {
				pay(occurrence{itemID, dateutil.CalendarDayUTC(due)}, id)
			}
		}
	}
	return slices.Concat(b.paidTwice(payments), paysTwoDates(settles, rows))
}

// readOccurrence reads a key of the list of paid due dates that belongs to a recurring item.
func readOccurrence(key string) (occurrence, bool) {
	at := strings.LastIndex(key, "|")
	if at < 0 {
		return occurrence{}, false
	}
	itemID, repeats := bills.RecurringIDFromAccount(key[:at])
	due, err := time.Parse(time.DateOnly, key[at+1:])
	return occurrence{itemID, due}, repeats && err == nil
}

func (b books) paidTwice(payments map[occurrence]map[string]domain.Transaction) []Finding {
	names := map[string]string{}
	for _, item := range b.Recurring {
		names[item.ID] = item.Label
	}
	var out []Finding
	for of, paid := range payments {
		if len(paid) < 2 {
			continue
		}
		found := Finding{Check: CheckPaidTwice, Severity: SevWarning, EntityType: "recurring",
			EntityID: domain.OccurrenceKey(of.itemID, of.due), Name: cmp.Or(names[of.itemID], of.itemID),
			AmountMinor: int64(len(paid)), OtherMinor: 1, Detail: "payments of one due date"}
		found.Records = []string{found.EntityID}
		for _, key := range slices.Sorted(maps.Keys(paid)) {
			found.Records = append(found.Records, paid[key].ID)
		}
		out = append(out, found)
	}
	return out
}

func paysTwoDates(settles map[string]map[occurrence]bool, rows map[string]domain.Transaction) []Finding {
	var out []Finding
	for id, dates := range settles {
		if len(dates) < 2 {
			continue
		}
		found := Finding{Check: CheckPaysTwoDates, Severity: SevWarning, EntityType: "transaction", EntityID: id, Name: rows[id].Desc,
			AmountMinor: int64(len(dates)), OtherMinor: 1, Records: []string{id}, Detail: "due dates that one transaction pays"}
		for of := range dates {
			found.Records = append(found.Records, fmt.Sprintf("%s|%s", of.itemID, dateutil.FormatDate(of.due)))
		}
		slices.Sort(found.Records[1:])
		out = append(out, found)
	}
	return out
}
