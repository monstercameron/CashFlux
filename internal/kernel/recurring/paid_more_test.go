// SPDX-License-Identifier: MIT

package recurring

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

// What was paid the last time is offered as the new amount only when it was more, and only for an item in use.
func TestTheLastPaymentWasMoreThanExpected(t *testing.T) {
	for paid, want := range map[int64]bool{62_00: true, 50_00: false, 40_00: false} {
		gym := bill("gym", day(3, 15))
		gym.Amount = usd(-50_00)
		_, api := setup(t, gym)
		if _, err := api.Pay(t.Context(), Payment{ID: "gym", Due: day(3, 15), Amount: usd(paid)}); err != nil {
			t.Fatal(err)
		}
		got, err := api.Item(t.Context(), "gym")
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Past) != 1 || (got.PaidMore != nil) != want || want && *got.PaidMore != usd(paid) {
			t.Errorf("paid %d: %v of %d past payments", paid, got.PaidMore, len(got.Past))
		}
		for name, change := range map[string]func(*Detail){
			"paused":      func(d *Detail) { d.Paused = true },
			"cancelled":   func(d *Detail) { d.CancelledOn = day(3, 18) },
			"said before": func(d *Detail) { d.Price = &PriceRise{} },
		} {
			other := got
			change(&other)
			if more := other.paidMore(); more != nil {
				t.Errorf("%s: %v", name, more)
			}
		}
	}
}

func TestWhatCanBecomeTheExpectedAmount(t *testing.T) {
	due := Due{}
	due.ItemID, due.Amount = "gym", usd(-50_00)
	for name, c := range map[string]struct {
		paid money.Money
		want bool
	}{
		"more":             {usd(62_00), true},
		"less":             {usd(40_00), true},
		"as expected":      {usd(50_00), false},
		"nothing":          {usd(0), false},
		"below zero":       {usd(-62_00), false},
		"another currency": {money.New(62_00, "EUR"), false},
	} {
		if got := due.NewPrice(c.paid); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	due.ItemID = ""
	if due.NewPrice(usd(62_00)) {
		t.Error("a payment without an item changes the price of one")
	}
}
