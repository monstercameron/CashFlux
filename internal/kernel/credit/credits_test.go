// SPDX-License-Identifier: MIT

package credit_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/credit"
)

func TestTheDaysOfMoneyNobodyCanTell(t *testing.T) {
	on := func(id string, month time.Month, day int) credit.Credit {
		return credit.Credit{TransactionID: id, Day: time.Date(2025, month, day, 0, 0, 0, 0, time.UTC)}
	}
	// They come by due date, the latest first, and by day within one.
	found := credit.Credits{on("a", time.November, 3), on("b", time.November, 9), on("c", time.November, 9), on("d", time.October, 1)}
	first, last := found.Days()
	if want := found[3].Day; !first.Equal(want) {
		t.Errorf("starts on %v, want %v", first, want)
	}
	if want := found[1].Day; !last.Equal(want) {
		t.Errorf("ends on %v, want %v", last, want)
	}
	if got := found.Last().TransactionID; got != "b" {
		t.Errorf("the last one is %q, want the first of that day", got)
	}
}
