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

	// More that comes from nowhere is not in the plan, and the page does not leave it at that.
	forms, err := api.Forms(t.Context(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.Raise(t.Context(), budgets.Raise{ID: "rent", Stamp: forms[0].Stamp, Amount: usd(10000)}); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("what is allowed on top", has(s, "All your income is planned, and your budgets allow $100 more in December 2026.", "Changed this once"))
}

// Report R7-S8-9: on a future month with money left to plan, "Decide what gets it"
// opens that month's plan instead of /allocate.
func TestFutureMonthLinkOpensMonthsPlanNotAllocate(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets?month=2026-04")
	s.WaitFor("future month decide link", has(s, "Decide what gets it"))
	href, _ := s.Find("link", "Decide what gets it").Attr("href")
	if href == "/allocate" || href != "/budgets?month=2026-04&open=plan" {
		t.Errorf("Simple future month Decide what gets it href = %q, want /budgets?month=2026-04&open=plan", href)
	}

	if _, err := api.SetMethod(t.Context(), budgets.ZeroBased); err != nil {
		t.Fatal(err)
	}
	s2 := open(t, app, api, "/budgets?month=2026-04")
	s2.WaitFor("zero-based future month plan link", has(s2, "Plan April 2026"))
	if href2, _ := s2.Find("link", "Plan April 2026").Attr("href"); href2 != "/budgets?month=2026-04&open=plan" {
		t.Errorf("ZeroBased future month Plan April 2026 href = %q, want /budgets?month=2026-04&open=plan", href2)
	}
	for _, a := range s2.QueryAll("a") {
		if h, _ := a.Attr("href"); h == "/allocate" {
			t.Errorf("ZeroBased future month still links to /allocate")
		}
	}
}
