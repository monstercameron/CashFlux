// SPDX-License-Identifier: MIT

package bills

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// BookingID identifies the booking of one due date of a recurring item. The ids of its
// transactions follow from it, so two devices that book the same due date make the same records.
func BookingID(recurringID string, due time.Time) string {
	var buf [64]byte
	b := append(buf[:0], "recurring:"...)
	b = strconv.AppendQuote(b, recurringID)
	b = append(b, ':')
	b = due.AppendFormat(b, dateutil.Layout)
	return string(b)
}

// BookedKey is where the app remembers that it has booked a due date. It stays when the
// transactions are edited or deleted, so the due date is never booked again.
func BookedKey(recurringID string, due time.Time) string {
	var buf [96]byte
	b := append(buf[:0], "recurring-occurrence:recurring:"...)
	b = strconv.AppendQuote(b, recurringID)
	b = append(b, ':')
	b = due.AppendFormat(b, dateutil.Layout)
	return string(b)
}

// RecurringBill is what a recurring item is called among bills.
func RecurringBill(recurringID string) string { return "recurring:" + recurringID }

// SettledBy returns the question whether nothing is left to do about a due date of a bill: somebody
// marked it as paid, a transaction was matched to it, or the app has booked it. marked is read with
// Paid, links are all links of the household, and booked says whether something is stored at a
// BookedKey.
func SettledBy(marked map[string]int64, links []domain.TxnLink, booked func(key string) (bool, error)) Settled {
	matched := map[string]bool{}
	for _, link := range links {
		if item, due, ok := link.OccurrenceRef(); ok {
			matched[billmatch.Key(item, due)] = true
		}
	}
	return func(billID string, due time.Time) (bool, error) {
		if _, ok := marked[domain.OccurrenceKey(billID, due)]; ok {
			return true, nil
		}
		item, repeats := RecurringIDFromAccount(billID)
		if !repeats {
			return false, nil
		}
		if matched[billmatch.Key(item, due)] {
			return true, nil
		}
		return booked(BookedKey(item, due))
	}
}

// Paid reads the list stored at PaidKey. raw is empty when nothing is stored yet.
func Paid(raw string) (map[string]int64, error) {
	paid := map[string]int64{}
	if raw == "" {
		return paid, nil
	}
	if err := json.Unmarshal([]byte(raw), &paid); err != nil {
		return nil, fmt.Errorf("bills: read what is paid: %w", err)
	}
	return paid, nil
}
