// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Allocate decides to move 100 euros to an account in dollars. Exactly 100 euros are moved two days later, but the bank
// credits a little less than the saved rate said, or the rate fell since. The decision has to be done then.
func TestATransferIntoAnotherCurrencyCarriesTheDecisionOut(t *testing.T) {
	for _, c := range []struct {
		name, rate string
		received   int64
		left       int64 // 900.00 EUR in dollars
	}{
		{"the control: the rate of the day of the decision", "1.10", 0, 990_00},
		{"the bank credits 109.40", "1.10", 109_40, 990_00},
		{"the rate fell to 1.08", "1.08", 0, 972_00},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newBooks(t)
			e.rate("EUR", "1.10")
			e.account("eur", "Euros", domain.TypeChecking, "EUR", 1000_00)
			e.account("inv", "Broker", domain.TypeInvestment, "USD", 0)
			hundred := money.New(100_00, "EUR")
			ask := allocation.Ask{Amount: &hundred, FromAccountID: "eur", Fixed: map[string]money.Money{"account:inv": hundred}}
			plan, err := e.h.Allocation.Plan(e.ctx, ask)
			e.ok(err)
			_, err = e.h.Allocation.Share(e.ctx, allocation.Share{ID: "s", Ask: ask, Stamp: plan.Stamp})
			e.ok(err)
			look := func() (int, money.Money) {
				plan, err := e.h.Allocation.Plan(e.ctx, allocation.Ask{})
				e.ok(err)
				home, err := e.h.Dashboard.Page(e.ctx, dashboard.View{})
				e.ok(err)
				return len(plan.Waiting), home.Spendable.Left.Amount
			}
			if waiting, left := look(); waiting != 1 || left != dollars(990_00) {
				t.Fatalf("after the decision %d wait and %v can be spent", waiting, left)
			}
			e.now = e.now.AddDate(0, 0, 2)
			if c.rate != "1.10" {
				e.rate("EUR", c.rate)
			}
			move := accounts.Transfer{ID: "x", FromAccountID: "eur", ToAccountID: "inv", Amount: hundred}
			if c.received != 0 {
				in := dollars(c.received)
				move.Received = &in
			}
			_, err = e.h.Accounts.Transfer(e.ctx, move)
			e.ok(err)
			if waiting, left := look(); waiting != 0 || left != dollars(c.left) {
				t.Errorf("the 100 euros are moved, but %d transfer still waits, and %v can be spent instead of %v", waiting, left, dollars(c.left))
			}
		})
	}
}
