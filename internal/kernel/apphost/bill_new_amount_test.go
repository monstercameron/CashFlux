// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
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

// A bill of the 31st that gets a new amount in April stays one of the 31st, and only what is due from then on has it.
func TestANewAmountKeepsTheDayOfABill(t *testing.T) {
	now := utcOn(2026, 4, 28).Add(12 * time.Hour)
	h := carHousehold(t, &now, 620_00, 31, 620_00)
	changeBill(t, h, "bill", func(item *domain.Recurring) { item.PaysAccountID, item.NextDue = "car", utcOn(2026, 3, 31) })
	sendToCar(t, h, "03", utcOn(2026, 3, 31), 620_00)
	form, err := h.Recurring.Form(t.Context(), "bill")
	if err != nil {
		t.Fatal(err)
	}
	form.Amount = money.New(-700_00, "USD")
	if _, err := h.Recurring.Edit(t.Context(), form); err != nil {
		t.Fatal(err)
	}
	if got := savedBill(t, h, "bill"); !got.NextDue.Equal(utcOn(2026, 3, 31)) || got.AmountOn(utcOn(2026, 3, 31)).Amount != -620_00 || got.AmountOn(utcOn(2026, 4, 30)).Amount != -700_00 {
		t.Errorf("it is due on %v, for %v and then %v", got.NextDue, got.AmountOn(utcOn(2026, 3, 31)), got.AmountOn(utcOn(2026, 4, 30)))
	}
	if got := openBills(t, h); len(got) != 2 || got["04-30"].Amount != -700_00 {
		t.Errorf("Bills lists %v", got)
	}
}
