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

func TestTwiceAYearBillOffersSaveUpSwitch(t *testing.T) {
	app := household(t, 2_000_00)
	s := open(t, app, "/recurring?open=new")
	s.WaitFor("new form open", has(s, "Which way does it go?"))

	s.Press("button", "More choices")
	s.Field("How often").Change("quarterly")
	s.WaitFor("quarterly shows save up switch", has(s, "Save up for it a little each month", "CashFlux keeps a goal for it, and its budget sets a part aside each month."))

	s.Field("How often").Change("twice-a-year")
	time.Sleep(50 * time.Millisecond)
	if !has(s, "Save up for it a little each month")() {
		t.Fatalf("twice-a-year hid 'Save up for it a little each month'")
	}

	s.Field("How often").Change("monthly")
	s.WaitFor("monthly hides save up switch", lacks(s, "Save up for it a little each month"))

	s.Field("How often").Change("twice-a-year")
	s.WaitFor("twice a year shows save up switch again", has(s, "Save up for it a little each month"))

	s.Fill("Name", "Auto insurance")
	s.Fill("Amount", "600")
	s.Press("switch", "Save up for it a little each month")
	s.PressInDrawer("Add bill")
	s.WaitFor("saved", has(s, "Auto insurance"))

	all := kerneltest.All(t, app.Fixture, kernel.Recurring)
	if len(all) != 1 || all[0].Cadence != domain.CadenceTwiceAYear || !all[0].SmoothIntoBudgets {
		t.Fatalf("saved recurring = %+v, want twice-a-year with SmoothIntoBudgets=true", all)
	}
}
