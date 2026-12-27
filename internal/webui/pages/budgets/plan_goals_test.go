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
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// Report R7-S8-8: when all income is planned ($2,400 of $2,400, Saving $0) and a goal
// asks for $76.93 a month, Budgets names what goals ask for under the plan.
func TestFullPlanNamesWhatGoalsAskFor(t *testing.T) {
	app := webuitest.New(t)
	f := app.Fixture
	dec27 := time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(dec27)

	api := budgets.New(f.Kernel)
	if _, err := api.SetMethod(t.Context(), budgets.ZeroBased); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetIncome(t.Context(), budgets.Income{Kind: budgets.FixedIncome, Fixed: usd(240000)}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "rent", Name: "Rent", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "rent", Name: "Rent", CategoryID: "rent", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(240000)},
	)
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{ID: "g1", Name: "Emergency", OwnerID: budgets.Shared, Kind: domain.GoalKindFinancial, TargetAmount: usd(100000), MonthlyContribution: usd(7693)},
	)

	s := open(t, app, api, "/budgets")
	s.WaitFor("full plan with goals line", has(s, "All your income is planned", "Your goals ask for $76.93 more"))
}
