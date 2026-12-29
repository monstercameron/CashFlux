// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestOneAccountShortAlertOffersTransactionsNotMoveMoney(t *testing.T) {
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{
		ID: "solo", Name: "Solo Checking", Type: domain.TypeChecking, Class: domain.ClassAsset,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", OpeningBalance: usd(-35_00),
	})
	kerneltest.Seed(t, app.Fixture, kernel.Recurring, domain.Recurring{
		ID: "rent", Label: "Rent", Amount: usd(-800_00), Cadence: domain.CadenceMonthly, NextDue: day(3, 25), AccountID: "solo",
	})
	s := open(t, app, "/recurring")
	s.WaitFor("overdrawn alert", has(s, "Solo Checking is overdrawn by $35."))
	if has(s, "Move money")() {
		t.Fatalf("1-account household must not offer Move money: %s", s.Text())
	}
	if !has(s, "Transactions")() {
		t.Fatalf("1-account household overdrawn alert must offer Transactions: %s", s.Text())
	}

	sHelp := open(t, app, "/recurring?open=help")
	sHelp.WaitFor("help drawer", has(sHelp, "Make a plan"))
	if has(sHelp, "Move money")() {
		t.Fatalf("1-account household help drawer must not offer Move money: %s", sHelp.Text())
	}
}
