// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// TestWatchBudgetsSayWhyInWords pins budgets-1 look F6: NearlyUsed and HeadingOver bars
// state why they are amber in words rather than relying on colour alone.
func TestWatchBudgetsSayWhyInWords(t *testing.T) {
	t.Run("nearly used", func(t *testing.T) {
		app, api := household(t)
		app.Clock.Set(date(time.March, 29))
		// Food has $600 limit and $172 spent; spend $340 more -> $512 spent (85% < 93% pace = NearlyUsed).
		kerneltest.Seed(t, app.Fixture, kernel.Transactions,
			domain.Transaction{ID: "food-big", Date: date(time.March, 15), CategoryID: "food", AccountID: "checking", Amount: usd(-34000)})
		s := open(t, app, api, "/budgets")
		s.WaitFor("nearly used text", has(s, "Nearly used up"))
	})

	t.Run("heading over", func(t *testing.T) {
		app, api := household(t)
		kerneltest.Seed(t, app.Fixture, kernel.Budgets,
			domain.Budget{ID: "hair", Name: "Haircuts", CategoryID: "hair", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(10000)})
		// $45 spent already on March 18 is fine; add $25 more early -> $70 spent on day 18 of 31 -> projected $120.55 (> $100).
		kerneltest.Seed(t, app.Fixture, kernel.Transactions,
			domain.Transaction{ID: "hair-2", Date: date(time.March, 10), CategoryID: "hair", AccountID: "checking", Amount: usd(-2500)})
		s := open(t, app, api, "/budgets")
		s.WaitFor("heading over text", has(s, "Heading over at this pace"))
	})
}
