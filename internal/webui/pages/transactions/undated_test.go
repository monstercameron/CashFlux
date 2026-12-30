// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestUndatedGroupHeading(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{
		ID: "undated", AccountID: "checking", Date: time.Time{}, Payee: "Lost receipt", CategoryID: "food", Amount: usd(-5_00),
	})
	s := real(t, app, "/transactions?months=all")
	s.WaitFor("undated heading", has(s, "No date"))
	if !without(s, "No category")() {
		t.Errorf("undated ByDay group rendered as 'No category':\n%s", s.Text())
	}
}
