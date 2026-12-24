// SPDX-License-Identifier: MIT

package bills

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// The formats are stored in people's data, so they cannot change.
func TestStoredNames(t *testing.T) {
	due := time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	if got := BookedKey(`a"b`, due); got != `recurring-occurrence:recurring:"a\"b":2026-03-04` {
		t.Errorf("booked key = %s", got)
	}
	if got := RecurringBill("r1"); got != "recurring:r1" {
		t.Errorf("bill = %s", got)
	}
}

func TestPaidReadsWhatMarkPaidWrote(t *testing.T) {
	due := time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	raw, err := MarkPaid("", "acc", due, time.Unix(7, 0))
	if err != nil {
		t.Fatal(err)
	}
	paid, err := Paid(raw)
	if err != nil || paid[domain.OccurrenceKey("acc", due)] != 7 || len(paid) != 1 {
		t.Errorf("paid = %v, %v", paid, err)
	}
	if paid, err = Paid(""); err != nil || len(paid) != 0 {
		t.Errorf("nothing stored: %v, %v", paid, err)
	}
	if _, err = Paid("{"); err == nil {
		t.Error("damaged data was read")
	}
}
