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

	t.Run("nearly used in budget drawer", func(t *testing.T) {
		app, api := household(t)
		app.Clock.Set(date(time.March, 29))
		kerneltest.Seed(t, app.Fixture, kernel.Transactions,
			domain.Transaction{ID: "food-big", Date: date(time.March, 15), CategoryID: "food", AccountID: "checking", Amount: usd(-34000)})
		s := open(t, app, api, "/budgets?open=food")
		s.WaitFor("drawer opens", has(s, "$512.00 of $600.00"))
		dialogs := s.QueryAll(`[role="dialog"]`)
		if len(dialogs) != 1 || !strings.Contains(dialogs[0].Text(), "Nearly used up") {
			t.Errorf("opened NearlyUsed budget drawer lacks 'Nearly used up'")
		}
	})

	t.Run("heading over in budget drawer", func(t *testing.T) {
		app, api := household(t)
		kerneltest.Seed(t, app.Fixture, kernel.Budgets,
			domain.Budget{ID: "hair", Name: "Haircuts", CategoryID: "hair", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(10000)})
		kerneltest.Seed(t, app.Fixture, kernel.Transactions,
			domain.Transaction{ID: "hair-2", Date: date(time.March, 10), CategoryID: "hair", AccountID: "checking", Amount: usd(-2500)})
		s := open(t, app, api, "/budgets?open=hair")
		s.WaitFor("drawer opens", has(s, "$70.00 of $100.00"))
		dialogs := s.QueryAll(`[role="dialog"]`)
		if len(dialogs) != 1 || !strings.Contains(dialogs[0].Text(), "Heading over at this pace") {
			t.Errorf("opened HeadingOver budget drawer lacks 'Heading over at this pace'")
		}
	})

	t.Run("nearly used in flex mode", func(t *testing.T) {
		app, api := household(t)
		app.Clock.Set(date(time.March, 29))
		if _, err := api.SetMethod(t.Context(), budgets.Flex); err != nil {
			t.Fatal(err)
		}
		if _, err := api.SetFlexAmount(t.Context(), budgets.FlexAmount{Day: date(time.March, 1), Amount: usd(25000), ForGood: true}); err != nil {
			t.Fatal(err)
		}
		// Food ($172) + Haircuts ($45) = $217 spent in March (86.8% of $250 on March 29 = NearlyUsed).
		s := open(t, app, api, "/budgets")
		s.WaitFor("flex row", has(s, "$217.00 of $250.00"))
		if !has(s, "Nearly used up")() {
			t.Errorf("flex NearlyUsed row lacks 'Nearly used up': %s", s.Text())
		}
	})
}
