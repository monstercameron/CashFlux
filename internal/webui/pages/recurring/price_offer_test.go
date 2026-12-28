// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// R7-S8-7: recording a higher payment ($62 instead of $50) offers "Use $62 from now on" in the
// Record payment form, and taking it updates the next due amount (and Undo restores $50).
func TestRecordHigherPaymentOffersUseNewPriceFromNowOn(t *testing.T) {
	app := household(t, 2_380_00, domain.Recurring{
		ID: "gym", Label: "Gym", Amount: usd(-50_00), Cadence: domain.CadenceMonthly,
		NextDue: time.Date(2026, time.December, 3, 0, 0, 0, 0, time.UTC), AccountID: "checking",
	})
	app.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))

	s := open(t, app, "/recurring?pay=gym&due=2026-12-03")
	s.WaitFor("pay form", has(s, "$50 was expected, due Dec 3."))
	s.Fill("Amount", "62")
	s.WaitFor("offer new price", has(s, "Use $62 from now on"))
	s.Press("switch", "Use $62 from now on")
	s.Press("button", "Record payment")
	s.WaitFor("paid toast", has(s, "Gym marked as paid"))

	if got := saved(t, app, "gym"); got.Amount != usd(-62_00) {
		t.Fatalf("next due amount = %v, want -$62.00", got.Amount)
	}
	txns := kerneltest.All(t, app.Fixture, kernel.Transactions)
	if len(txns) != 1 || txns[0].Amount != usd(-62_00) {
		t.Fatalf("booked = %+v, want one -$62.00 payment", txns)
	}

	// Undo restores both the booked payment and the old $50 expected amount.
	s.Press("button", "Undo")
	s.WaitFor("undone", has(s, "Undone"))
	if got := saved(t, app, "gym"); got.Amount != usd(-50_00) {
		t.Fatalf("amount after Undo = %v, want -$50.00", got.Amount)
	}
	if txns := kerneltest.All(t, app.Fixture, kernel.Transactions); len(txns) != 0 {
		t.Fatalf("transactions after Undo = %+v, want none", txns)
	}
}

// R7-S8-7: even after a higher payment was already recorded or matched without toggling the switch,
// opening the bill drawer offers "Use $62 from now on".
func TestBillDrawerOffersNewPriceAfterSingleHigherPayment(t *testing.T) {
	app := household(t, 2_380_00, domain.Recurring{
		ID: "gym", Label: "Gym", Amount: usd(-50_00), Cadence: domain.CadenceMonthly,
		NextDue: time.Date(2026, time.December, 3, 0, 0, 0, 0, time.UTC), AccountID: "checking",
	})
	app.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))

	s := open(t, app, "/recurring?pay=gym&due=2026-12-03")
	s.WaitFor("pay form", has(s, "$50 was expected, due Dec 3."))
	s.Fill("Amount", "62")
	s.Press("button", "Record payment")
	s.WaitFor("paid toast", has(s, "Gym marked as paid"))
	if got := saved(t, app, "gym").Amount; got != usd(-50_00) {
		t.Fatalf("amount changed without opting in: %v", got)
	}

	s = open(t, app, "/recurring?open=gym")
	s.WaitFor("offer in drawer", has(s, "$12 more than expected", "Use $62 from now on"))
	s.Press("button", "Use $62 from now on")
	s.WaitFor("price updated", has(s, "Price changed", "Gym is $62 every month."))
	if got := saved(t, app, "gym").Amount; got != usd(-62_00) {
		t.Fatalf("amount after taking drawer offer = %v, want -$62.00", got)
	}
}

// Nothing is not a payment. The kernel says so, and the form stays as it is.
func TestNothingIsNotAPayment(t *testing.T) {
	app := household(t, 2_380_00, domain.Recurring{
		ID: "gym", Label: "Gym", Amount: usd(-50_00), Cadence: domain.CadenceMonthly,
		NextDue: time.Date(2026, time.December, 3, 0, 0, 0, 0, time.UTC), AccountID: "checking",
	})
	app.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
	s := open(t, app, "/recurring?pay=gym&due=2026-12-03")
	s.WaitFor("pay form", has(s, "$50 was expected, due Dec 3."))
	s.Fill("Amount", "0")
	s.WaitFor("no offer", lacks(s, "from now on"))
	s.Press("button", "Record payment")
	s.WaitFor("why not", has(s, "Enter an amount above zero."))
	if txns := kerneltest.All(t, app.Fixture, kernel.Transactions); len(txns) != 0 {
		t.Fatalf("booked = %+v", txns)
	}
}
