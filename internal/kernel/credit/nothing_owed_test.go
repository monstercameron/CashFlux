// SPDX-License-Identifier: MIT

package credit_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/credit"
)

// Nothing is owed on the card in yen, so what is owed on all cards lacks nothing, as on Accounts and Home. Once something
// is owed on it the total names the currency.
func TestACardWithNothingOwedNeedsNoRateForTheTotal(t *testing.T) {
	for owed, want := range map[int64]int{0: 0, 1: 1} {
		_, api := household(t, card("dollars", 100_00, 1000_00), in("JPY", card("yen", owed, 1000)))
		got := page(t, api, "").Answer
		if got.Case != credit.Low || got.Owed.Amount != usd(100_00) || len(got.Owed.Missing) != want {
			t.Errorf("with %d yen owed: %s, %+v", owed, got.Case, got.Owed)
		}
	}
}
