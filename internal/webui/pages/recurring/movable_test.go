// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestYearlyBillDueBeyondForecastOffersMoveAndSkip(t *testing.T) {
	app := household(t, 2_000_00, domain.Recurring{
		ID: "club", Label: "Annual Club", Amount: usd(-200_00), Cadence: domain.CadenceYearly,
		NextDue: day(5, 20), AccountID: "checking",
	})
	s := open(t, app, "/recurring?open=club")
	s.WaitFor("club drawer", has(s, "Annual Club is $200 every year."))
	s.PressInDrawer("More")
	s.WaitFor("move and skip in menu", has(s, "Move to another day", "Leave it out this time"))
}
