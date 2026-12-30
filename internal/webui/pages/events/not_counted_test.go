// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package events_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestNotCountedPaymentsAreExplained(t *testing.T) {
	app, api := household(t)
	excluded := domain.Transaction{
		ID: "out", AccountID: "card", Payee: "Ignored Shop", Date: app.Today(),
		Amount: money.New(-1500, "USD"), ExcludeFromReports: true,
	}
	future := domain.Transaction{
		ID: "later", AccountID: "card", Payee: "Future Flight", Date: app.Today().AddDate(0, 0, 7),
		Amount: money.New(-2000, "USD"),
	}
	refund := domain.Transaction{
		ID: "hotel-refund", AccountID: "card", Payee: "Hotel", Date: app.Today(),
		Amount: money.New(2550, "USD"),
	}
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, excluded, future, refund)
	kerneltest.Seed(t, app.Fixture, kernel.TxnLinks, domain.RefundLink("hotel", "hotel-refund", app.Today()))
	for _, id := range []string{"out", "later"} {
		if _, err := api.SetTagged(t.Context(), "trip", id, true); err != nil {
			t.Fatal(err)
		}
	}

	s := open(t, app, api, "/events")
	s.WaitFor("the netted cost", has(s,
		"Portugal has cost $100 so far.",
		"1 payment is left out of your reports and not counted.",
		"1 payment is dated later and not counted yet.",
		"1 left out of reports",
		"1 dated later",
	))
	s.Press("button", "Choose payments for Portugal")
	s.WaitFor("drawer notes", has(s,
		"Portugal costs $100 with 4 payments.",
		"1 payment is left out of your reports and not counted.",
		"1 payment is dated later and not counted yet.",
		"Left out of reports",
		"Dated later",
	))
	// Unticking the linked refund leaves the netted cost at $100.
	s.Press("checkbox", "Hotel belongs to Portugal")
	s.WaitFor("netted cost without refund ticked", has(s, "Portugal costs $100 with 3 payments."))
}
