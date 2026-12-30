// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestTasteConsistency pins budgets-1 for-taste 2, 3, 4, and 5:
// - DayStarts capitalizes standalone "Today" in Where it went and Still to pay tables.
// - FullAmount prints cents (.00) in Earlier periods table columns.
// - One-member budget bars read "Only what <name> spends".
// - Under "One amount" in How you budget, one sentence reassures that budgets are kept.
func TestTasteConsistency(t *testing.T) {
	t.Run("drawer tables capitalize day and align decimals", func(t *testing.T) {
		app, api := household(t)
		yesterday := date(time.March, 17)
		tomorrow := date(time.March, 19)
		kerneltest.Seed(t, app.Fixture, kernel.Transactions,
			domain.Transaction{ID: "yest-food", Date: yesterday, Payee: "Corner Mart", CategoryID: "food", AccountID: "checking", Amount: usd(-1000)})
		kerneltest.Seed(t, app.Fixture, kernel.Recurring,
			domain.Recurring{ID: "food-box", Label: "Food box", CategoryID: "food", AccountID: "checking", Amount: usd(-2500), Cadence: domain.CadenceMonthly, NextDue: tomorrow})
		s := open(t, app, api, "/budgets?open=food")
		s.WaitFor("days capitalized in table cells", func() bool {
			cells := s.QueryAll(`[role="dialog"] tbody td, [role="dialog"] [role="cell"]`)
			saw := map[string]bool{}
			for _, cell := range cells {
				saw[cell.Text()] = true
			}
			return saw["Tomorrow"] && saw["Yesterday"]
		})
		s.WaitFor("earlier periods show .00", has(s, "$310.00", "$600.00", "$290.00 left", "$638.00", "$38.00 over"))
		s = open(t, app, api, "/budgets?month=2026-02&open=close")
		s.WaitFor("closing overspent column shows .00", has(s, "$38.00 over"))
	})

	t.Run("closing partial note has full stop before missing rate text", func(t *testing.T) {
		app, api := household(t)
		kerneltest.Seed(t, app.Fixture, kernel.Accounts,
			domain.Account{ID: "chf-acct", Name: "Swiss", Type: domain.TypeChecking, Currency: "CHF", OwnerID: "shared"})
		kerneltest.Seed(t, app.Fixture, kernel.Budgets,
			domain.Budget{ID: "swiss-food", Name: "Swiss food", CategoryID: "hair", OwnerID: "shared", Period: domain.PeriodMonthly, Limit: money.New(1000, "CHF")})
		kerneltest.Seed(t, app.Fixture, kernel.Transactions,
			domain.Transaction{ID: "chf-1", Date: date(time.February, 10), CategoryID: "hair", AccountID: "chf-acct", Amount: money.New(-2000, "CHF")})
		s := open(t, app, api, "/budgets?month=2026-02&open=close")
		s.WaitFor("closing partial note full stop", has(s, "$38 over. That leaves out amounts in CHF", "$38.00 over"))
	})

	t.Run("one-member note and flex keep-budgets note", func(t *testing.T) {
		app, api := household(t)
		kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "ana", Name: "Ana"})
		kerneltest.Seed(t, app.Fixture, kernel.Budgets,
			domain.Budget{ID: "cuts", Name: "Ana’s hair", CategoryID: "hair", OwnerID: "ana", Scope: domain.ScopeIndividual, Period: domain.PeriodMonthly, Limit: usd(6000)})
		s := open(t, app, api, "/budgets")
		s.WaitFor("owner note", has(s, "Only what Ana spends"))
		s = open(t, app, api, "/budgets?open=rules")
		s.WaitFor("flex keep-budgets reassurance", has(s, "Your budgets are kept and come back if you switch back."))
		_ = time.UTC
	})
}
