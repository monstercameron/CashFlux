// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Somebody adds a bill that they have been paying for a while. A payment from before that belongs to a due date
// that CashFlux does not know, and had lowered the first one that it does know. One that is made from then on, after
// the due date before was paid, or nearer to the first one is ahead for that.
func TestAPaymentFromBeforeABillLowersNothing(t *testing.T) {
	first := utcOn(2026, 4, 12)
	for name, c := range map[string]struct {
		added time.Time
		paid  map[string]time.Time
		want  int64 // what is left of the bill of April
	}{
		"late, before it was added":             {utcOn(2026, 3, 25), map[string]time.Time{"a": utcOn(2026, 3, 20)}, 620_00},
		"nobody knows when it was added":        {time.Time{}, map[string]time.Time{"a": utcOn(2026, 3, 20)}, 620_00},
		"in time, before it was added":          {utcOn(2026, 3, 25), map[string]time.Time{"a": utcOn(2026, 3, 10)}, 620_00},
		"ahead, as March was paid":              {utcOn(2026, 4, 1), map[string]time.Time{"a": utcOn(2026, 3, 12), "b": utcOn(2026, 3, 30)}, 0},
		"late and ahead":                        {utcOn(2026, 4, 1), map[string]time.Time{"a": utcOn(2026, 3, 20), "b": utcOn(2026, 3, 30)}, 0},
		"ahead, after it was added":             {utcOn(2026, 3, 25), map[string]time.Time{"a": utcOn(2026, 3, 30)}, 0},
		"a few days early, and only then added": {utcOn(2026, 4, 11), map[string]time.Time{"a": utcOn(2026, 4, 7)}, 0},
		"always a few days early":               {time.Time{}, map[string]time.Time{"a": utcOn(2026, 2, 7), "b": utcOn(2026, 3, 7), "c": utcOn(2026, 4, 7)}, 0},
		"on the day it was added":               {utcOn(2026, 3, 25), map[string]time.Time{"a": utcOn(2026, 3, 25)}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			now := utcOn(2026, 4, 11).Add(12 * time.Hour)
			h := carHousehold(t, &now, 620_00, 12, 620_00)
			changeBill(t, h, "bill", func(item *domain.Recurring) { item.NextDue, item.PaysAccountID, item.CreatedAt = first, "car", c.added })
			for id, day := range c.paid {
				sendToCar(t, h, id, day, 620_00)
			}
			now = first.Add(12 * time.Hour)
			if got := openBills(t, h)["04-12"]; -got.Amount != c.want {
				t.Errorf("%v is left of April, want %d", got, c.want)
			}
		})
	}
}

// A bill that got a new amount, or another next date, forgot which months were paid. A payment that had come late
// for one of them paid the next month too.
func TestALatePaymentStaysWithItsMonthWhenTheBillChanges(t *testing.T) {
	for name, edit := range map[string]func(t *testing.T, h *Host){
		"a new amount": func(t *testing.T, h *Host) {
			form, err := h.Recurring.Form(t.Context(), "bill")
			if err != nil {
				t.Fatal(err)
			}
			form.Amount, form.PaysAccountID = money.New(-700_00, "USD"), "car"
			if _, err := h.Recurring.Edit(t.Context(), form); err != nil {
				t.Fatal(err)
			}
		},
		"another next date": func(t *testing.T, h *Host) {
			form, err := h.Recurring.Form(t.Context(), "bill")
			if err != nil {
				t.Fatal(err)
			}
			form.NextDue, form.PaysAccountID = utcOn(2026, 5, 12), "car"
			if _, err := h.Recurring.Edit(t.Context(), form); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			now := utcOn(2026, 3, 1).Add(12 * time.Hour)
			h := carHousehold(t, &now, 620_00, 12, 620_00)
			changeBill(t, h, "bill", func(item *domain.Recurring) { item.PaysAccountID, item.CreatedAt = "car", now })
			sendToCar(t, h, "03", utcOn(2026, 3, 12), 620_00)
			now = utcOn(2026, 4, 25).Add(12 * time.Hour)
			sendToCar(t, h, "04", utcOn(2026, 4, 20), 620_00)
			before := savedBill(t, h, "bill")
			edit(t, h)
			after := savedBill(t, h, "bill")
			if after.Amount == before.Amount && !after.NextDue.Equal(utcOn(2026, 5, 12)) {
				t.Fatalf("next on %v", after.NextDue)
			}
			now = utcOn(2026, 5, 12).Add(12 * time.Hour)
			want := after.Amount
			if got := openBills(t, h); len(got) != 1 || got["05-12"] != want {
				t.Errorf("Bills lists %v, want %v for May (the bill was %v)", got, want, before.Amount)
			}
		})
	}
}

// changeBill saves a record of a bill as some other version of the app may have it.
func changeBill(t *testing.T, h *Host, id string, edit func(*domain.Recurring)) {
	t.Helper()
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.bill", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		item, err := kernel.Require(tx, kernel.Recurring, id)
		if err != nil {
			return err
		}
		edit(&item)
		return kernel.Put(tx, kernel.Recurring, item)
	}}); err != nil {
		t.Fatal(err)
	}
}
