// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestMoveBillAfterUnratedStopsAtOpensMoveForm reproduces F5: moving a rated bill due after an
// unrated StopsAt bill must open the Move form drawer instead of closing into a dead-end ?try= URL.
func TestMoveBillAfterUnratedStopsAtOpensMoveForm(t *testing.T) {
	chfBill := domain.Recurring{
		ID: "chf", Label: "Swiss Bill", Amount: money.New(-500_00, "CHF"),
		Cadence: domain.CadenceMonthly, NextDue: day(3, 22), DueDay: 22, AccountID: "swiss",
	}
	net := item("net", "Internet", -60_00, day(3, 25))
	rent := item("rent", "Rent", -800_00, day(3, 20))
	app := household(t, 1_000_00, rent, chfBill, net)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{
		ID: "swiss", Name: "Swiss", Type: domain.TypeChecking, Currency: "CHF",
	})

	s := open(t, app, "/recurring?open=net")
	s.WaitFor("net drawer", has(s, "Internet is $60 every month."))
	dialogs := s.QueryAll("[role=dialog] button")
	for _, b := range dialogs {
		if strings.Contains(b.Text(), "More") {
			s.User.Click(b)
			break
		}
	}
	s.WaitFor("move entry", has(s, "Move to another day"))
	s.User.Click(s.Find("menuitem", "Move to another day"))
	s.Flush()

	s.WaitFor("move form opens", has(s, "New day"))
	if q := s.Router().Location(rx.Untracked()).RawQuery; !strings.Contains(q, "move=net") {
		t.Fatalf("query = %q, want move=net", q)
	}
	if s.Find("button", "Move payment") == nil {
		t.Fatalf("Move payment button not found; page=%s", s.Text())
	}
}
