// SPDX-License-Identifier: MIT

package bills

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
)

// BookingID identifies the booking of one due date of a recurring item. The ids of its
// transactions follow from it, so two devices that book the same due date make the same records.
func BookingID(recurringID string, due time.Time) string {
	return fmt.Sprintf("recurring:%q:%s", recurringID, dateutil.FormatDate(due))
}

// BookedKey is where the app remembers that it has booked a due date. It stays when the
// transactions are edited or deleted, so the due date is never booked again.
func BookedKey(recurringID string, due time.Time) string {
	return "recurring-occurrence:" + BookingID(recurringID, due)
}

// RecurringBill is what a recurring item is called among bills.
func RecurringBill(recurringID string) string { return "recurring:" + recurringID }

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
