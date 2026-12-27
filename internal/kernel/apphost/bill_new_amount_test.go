// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

// A new amount of a bill is for the payments that are still to come. The payments of the months before it had
// become parts of the new amount, and Bills listed those months as late.
func TestANewAmountOfABillLeavesPaidMonthsAlone(t *testing.T) {
	now := utcOn(2026, 5, 20).Add(12 * time.Hour)
	h := carHousehold(t, &now, 620_00, 12, 620_00)
	form, err := h.Recurring.Form(t.Context(), "bill")
	if err != nil {
		t.Fatal(err)
	}
	form.PaysAccountID = "car"
	if _, err := h.Recurring.Edit(t.Context(), form); err != nil {
		t.Fatal(err)
	}
	for _, day := range []time.Time{utcOn(2026, 3, 12), utcOn(2026, 4, 12), utcOn(2026, 5, 12)} {
		sendToCar(t, h, day.Format("01"), day, 620_00)
	}
	if form, err = h.Recurring.Form(t.Context(), "bill"); err != nil {
		t.Fatal(err)
	}
	form.Amount = money.New(-700_00, "USD")
	if _, err := h.Recurring.Edit(t.Context(), form); err != nil {
		t.Fatal(err)
	}
	if got := openBills(t, h); len(got) != 0 {
		t.Errorf("in May Bills lists %v", got)
	}
	now = utcOn(2026, 6, 10).Add(12 * time.Hour)
	sendToCar(t, h, "06", now, 700_00)
	now = utcOn(2026, 7, 1).Add(12 * time.Hour)
	if got := openBills(t, h); len(got) != 0 {
		t.Errorf("in July Bills lists %v", got)
	}
}
