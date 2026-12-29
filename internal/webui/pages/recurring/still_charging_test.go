// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestStillChargingUnratedCurrencyDoesNotShowZero(t *testing.T) {
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{
			ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset,
			OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", OpeningBalance: usd(2_000_00),
		},
		domain.Account{
			ID: "chf", Name: "Swiss Account", Type: domain.TypeChecking, Class: domain.ClassAsset,
			OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "CHF", OpeningBalance: money.New(500_00, "CHF"),
		},
	)
	kerneltest.Seed(t, app.Fixture, kernel.Recurring, domain.Recurring{
		ID: "s1", Label: "SwissStream", Amount: money.New(-15_00, "CHF"),
		Cadence: domain.CadenceMonthly, NextDue: day(4, 1), AccountID: "chf",
	})
	kerneltest.Seed(t, app.Fixture, kernel.Cancellations, domain.SubscriptionCancellation{
		ID: "cancelled-swissstream", SubName: "SwissStream", CancelledOn: day(2, 1),
	})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "c1", AccountID: "chf", Date: day(2, 20), Payee: "SwissStream", Amount: money.New(-15_00, "CHF")},
		domain.Transaction{ID: "c2", AccountID: "chf", Date: day(3, 10), Payee: "SwissStream", Amount: money.New(-15_00, "CHF")},
	)

	for _, path := range []string{"/recurring", "/recurring?open=check", "/recurring?open=s1"} {
		t.Run(path, func(t *testing.T) {
			s := open(t, app, path)
			s.WaitFor("still charging shown", has(s, "SwissStream"))
			s.WaitFor("CHF mentioned", has(s, "CHF"))
			txt := s.Text()
			if strings.Contains(txt, "charged $0") || strings.Contains(txt, "$0 in ") {
				t.Fatalf("%s showed $0 for unrated CHF charges: %s", path, txt)
			}
		})
	}
}
