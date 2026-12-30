// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// The history of an account offered "90 days" where the other pages offer "6 months".
func TestHistoryIsChosenInMonths(t *testing.T) {
	app, api := household(t, checking())
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "first", AccountID: "checking", Date: time.Date(2024, time.May, 5, 0, 0, 0, 0, time.UTC), Amount: usd(1_00), Desc: "First"})
	s := open(t, app, api, "/accounts?open=checking")
	s.WaitFor("half a year", has(s, "Balance since Sep 18, 2025", "6 months", "12 months"))
	for choice, since := range map[string]string{"12 months": "Balance since Mar 18, 2025", "All": "Balance since May 5, 2024", "6 months": "Balance since Sep 18, 2025"} {
		inDrawer(s, choice)
		s.WaitFor(choice, has(s, since))
	}
}
