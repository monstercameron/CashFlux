// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBudgetWithSmoothedBillSaysPaidFromAside(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Categories, domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense})
	kerneltest.Seed(t, app.Fixture, kernel.Budgets, domain.Budget{
		ID: "b-home", Name: "House", CategoryID: "home", CategoryIDs: []string{"home"},
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(100_00, "USD"),
	})
	kerneltest.Seed(t, app.Fixture, kernel.Recurring, domain.Recurring{
		ID: "car", Label: "Car insurance", CategoryID: "home", AccountID: "checking",
		Amount: money.New(-600_00, "USD"), Cadence: domain.CadenceYearly, NextDue: march(15), SmoothIntoBudgets: true,
	})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "car-pay", AccountID: "checking", CategoryID: "home", Payee: "Car insurance", Desc: "Car insurance", Date: march(15), Amount: money.New(-600_00, "USD")},
		domain.Transaction{ID: "lamp", AccountID: "checking", CategoryID: "home", Payee: "Hardware", Desc: "Hardware", Date: march(10), Amount: money.New(-4_01, "USD")},
	)
	s := real(t, app, "/transactions?budget=b-home")
	s.WaitFor("budget answer", has(s, "House", "$604.01"))
	if !strings.Contains(s.Text(), "$600 of it was paid from what you had put aside.") {
		t.Fatalf("missing paid-from-aside sentence; page says:\n%s", s.Text())
	}
}
