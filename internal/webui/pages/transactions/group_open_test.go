// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestGroupShowAllMatchesFilter(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Categories,
		domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
		domain.Category{ID: "bakery", Name: "Bakery", ParentID: "food", Kind: domain.KindExpense},
	)
	for i := range 11 {
		kerneltest.Seed(t, app.Fixture, kernel.Transactions,
			domain.Transaction{ID: fmt.Sprintf("k%02d", i), AccountID: "checking", Payee: "Kiosk", Desc: "Kiosk", CategoryID: "food", Date: march(1 + i), Amount: money.New(-200_00, "USD")},
		)
	}
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "b1", AccountID: "checking", Payee: "Baker", Desc: "Baker", CategoryID: "bakery", Date: march(3), Amount: money.New(-5_00, "USD")},
	)
	s := real(t, app, "/transactions?by=category")
	s.WaitFor("grouped by category", has(s, "Groceries", "Bakery", "Kiosk"))
	if strings.Contains(s.Text(), "Show all 12") {
		t.Fatalf("Groceries group button claims Show all 12 even though opening Groceries also shows Bakery:\n%s", s.Text())
	}
	if !strings.Contains(s.Text(), "Show everything in Groceries") {
		t.Fatalf("expected Show everything in Groceries button, got:\n%s", s.Text())
	}
}
