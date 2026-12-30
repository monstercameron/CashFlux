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
	if OfDebt(RecurringBill("r1")) || !OfDebt("visa") {
		t.Error("a repeating payment is taken for what a debt asks for, or the other way round")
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

func TestBookedOf(t *testing.T) {
	due := time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	for _, id := range []string{"rent", `a"b`, "a:b", "", "año\n"} {
		if got, day, ok := BookedOf(BookedKey(id, due)); !ok || got != id || !day.Equal(due) {
			t.Errorf("BookedOf(BookedKey(%q)) = %q, %s, %v", id, got, day, ok)
		}
	}
	for _, key := range []string{"", PaidKey, BookedPrefix, BookedPrefix + `"rent"`, BookedPrefix + `"rent":`, BookedPrefix + `"rent":2026-02-30`,
		BookedPrefix + `rent:2026-03-04`, BookedPrefix + `"rent"2026-03-04`, BookedPrefix + "`rent`:2026-03-04", "x" + BookedKey("rent", due), BookedKey("rent", due) + "x"} {
		if id, day, ok := BookedOf(key); ok {
			t.Errorf("BookedOf(%q) = %q, %s", key, id, day)
		}
	}
}
