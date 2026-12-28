// SPDX-License-Identifier: MIT

package domain

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

// An earlier amount of a damaged file that does not say its currency is in that of the bill.
func TestAnEarlierAmountWithoutACurrency(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC) }
	r := Recurring{Amount: money.New(-900, "EUR"), PastAmounts: []PastAmount{{Until: day(10), Amount: money.Money{Amount: -500}}}}
	if before, now := r.AmountOn(day(10)), r.AmountOn(day(11)); before != money.New(-500, "EUR") || now != money.New(-900, "EUR") {
		t.Errorf("it was %v and is %v", before, now)
	}
}
