// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestFutureOverBudgetDoesNotShowRawKey(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "tx-future-over", AccountID: "checking", Date: date(time.April, 2), Payee: "Catering", CategoryID: "food", Amount: usd(-75000)},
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
