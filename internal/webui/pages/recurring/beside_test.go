// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// The card asks for $35.00 each month. The form says what a smaller bill for it means, and stops when the bill is
// the payment.
func TestTheFormSaysThatASmallBillComesOnTopOfTheCard(t *testing.T) {
	const onTop = "This comes on top of the $35 that Sapphire Card asks for each month."
	app := household(t, 5_000_00, item("extra", "Extra for the card", -10_00, day(3, 25), func(r *domain.Recurring) { r.PaysAccountID = "card" }))
	s := open(t, app, "/recurring?edit=extra")
	s.WaitFor("what it means", has(s, onTop))
	s.Field("Amount").Input("35.00")
	s.WaitFor("the payment itself", lacks(s, onTop))
}
