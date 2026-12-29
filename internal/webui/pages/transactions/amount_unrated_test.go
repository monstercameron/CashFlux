// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestAmountFilterUnratedMessage(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "swiss", Name: "Alps", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "CHF"},
	)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "chf-1", AccountID: "swiss", Date: march(10), Payee: "Ski", CategoryID: "food", Amount: money.New(-50_00, "CHF")},
	)
	s := real(t, app, "/transactions?account=swiss&min=1")
	s.WaitFor("uncompared alert", has(s, "1 transaction has no exchange rate and cannot be compared."))
}
