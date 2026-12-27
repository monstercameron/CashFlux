// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// Report R7-S8-2: the plan drawer shows "Need" / "Want" on each spending row and
// lets the person toggle it right in the row and save the change.
func TestPlanDrawerTogglesNeedAndWantInRow(t *testing.T) {
	app := webuitest.New(t)
	f := app.Fixture
	api := budgets.New(f.Kernel)
	if _, err := api.SetMethod(t.Context(), budgets.ZeroBased); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetIncome(t.Context(), budgets.Income{Kind: budgets.FixedIncome, Fixed: usd(240000)}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "housing", Name: "Housing", Kind: domain.KindExpense, Need: domain.NeedNeed},
		domain.Category{ID: "eating", Name: "Eating out", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "housing", Name: "Housing", CategoryID: "housing", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(90000)},
		domain.Budget{ID: "eating", Name: "Eating out", CategoryID: "eating", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(15000)},
	)

	s := open(t, app, api, "/budgets?open=plan&start=split")
	s.WaitFor("need/want buttons in rows", func() bool {
		return s.Find("button", "Housing: Need. Switch to Want") != nil &&
			s.Find("button", "Eating out: Want. Switch to Need") != nil
	})
	s.Press("button", "Eating out: Want. Switch to Need")
	s.WaitFor("eating toggled to need", func() bool {
		return s.Find("button", "Eating out: Need. Switch to Want") != nil
	})
	s.Press("button", "Save the plan")
	s.WaitFor("plan drawer closed", closed(s))
	s.WaitFor("toast counts distinct changed budgets", has(s, "March 2026 is planned, 2 budgets changed"))

	cats := kerneltest.All(t, f, kernel.Categories)
	for _, c := range cats {
		if c.ID == "eating" && c.Need != domain.NeedNeed {
			t.Errorf("saved eating Need = %q, want need", c.Need)
		}
	}
}
