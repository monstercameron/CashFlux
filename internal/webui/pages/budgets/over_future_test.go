// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// March spends $1,500 more than Food allows, and that comes off what April allows.
func TestFutureOverBudgetDoesNotShowRawKey(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{ID: "food", Name: "Food", CategoryID: "food", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(60000), Rollover: true, RolloverStart: date(time.March, 1)})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "tx-over", AccountID: "checking", Date: date(time.March, 6), Payee: "Catering", CategoryID: "food", Amount: usd(-210000)},
	)
	s := open(t, app, api, "/budgets?month=2026-04")
	s.WaitFor("future over budget", has(s, "is already"))
	text := s.Text()
	if strings.Contains(text, "web.budgets.alert.over") {
		t.Fatalf("future month rendered raw localization key:\n%s", text)
	}
	if !strings.Contains(text, "is already") || !strings.Contains(text, "over.") {
		t.Errorf("expected future over-budget alert copy, got:\n%s", text)
	}
}
