// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Two devices could leave transactions in two currencies on one account, and its balance left some of them out without
// a word on the page. The page says so, and one press gives each currency an account.
func TestThePageSeparatesAnAccountWithTwoCurrencies(t *testing.T) {
	app, api := household(t, checking(), savings())
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "bread", AccountID: "savings", Date: app.Fixture.Clock.Now(), Desc: "Bread", Amount: money.New(-5_00, "EUR")},
		domain.Transaction{ID: "milk", AccountID: "savings", Date: app.Fixture.Clock.Now(), Desc: "Milk", Amount: money.New(-7_00, "EUR")})
	s := open(t, app, api, "/accounts")
	const said = "Rainy Day Savings has 2 transactions in EUR that its balance leaves out."
	s.WaitFor("the page to say it", has(s, said))
	s = open(t, app, api, "/accounts?open=savings")
	s.WaitFor("the drawer to say it", has(s, said))
	s.Press("button", "Separate by currency")
	s.WaitFor("the message", has(s, "Each currency has its own account now"))
	s.WaitFor("the new account", has(s, "Rainy Day Savings (EUR)"))
	for _, x := range kerneltest.All(t, app.Fixture, kernel.Transactions) {
		if (x.ID == "bread" || x.ID == "milk") && x.AccountID != "savings-in-eur" {
			t.Errorf("%s is on %s", x.Desc, x.AccountID)
		}
	}
}
