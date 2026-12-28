// SPDX-License-Identifier: MIT

package investments_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/investments"
)

// Shares bought on the last day of February are held for more than a year from March 1 (Revenue Ruling
// 66-7), also when the next year has a February 29.
func TestBoughtOnTheLastDayOfFebruary(t *testing.T) {
	_, api := traded(t)
	works(t)(api.Add(t.Context(), investments.Draft{ID: "feb", AccountID: "broker", Details: investments.Details{Name: "Feb"}, Shares: one, Paid: new(usd(100)), Bought: on(2023, 2, 28)}))
	stamp := open(t, api, "feb").Stamp
	for sold, long := range map[time.Time]bool{on(2024, 2, 28): false, on(2024, 2, 29): false, on(2024, 3, 1): true} {
		out, err := api.PreviewSell(t.Context(), investments.Order{ID: "s", HoldingID: "feb", Day: sold, Shares: one, Received: usd(200), Stamp: stamp})
		if err != nil || (out.Parts.Long != nil) != long || (out.Parts.Short != nil) == long {
			t.Errorf("sold on %s: %+v, %v", sold.Format(time.DateOnly), out.Parts, err)
		}
	}
}
