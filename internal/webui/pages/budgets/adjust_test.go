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

// Report R7-squad-2-8: "Change all amounts" must count the exact same budgets
// in its opening sentence and in its preview sentence, excluding tracking-only
// budgets and including saving budgets in both count and sum.
func TestAdjustAllCountMatchesSumWithSavingAndTrackingOnlyBudgets(t *testing.T) {
	app := webuitest.New(t)
	f := app.Fixture
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "rent", Name: "Rent", Kind: domain.KindExpense},
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
		domain.Category{ID: "save", Name: "Save", Kind: domain.KindExpense},
		domain.Category{ID: "gym", Name: "Watch gym", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, MonthlySavings: usd(30000)},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "rent", Name: "Rent", CategoryID: "rent", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(120000)},
		domain.Budget{ID: "food", Name: "Food", CategoryID: "food", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(60000)},
		domain.Budget{ID: "fun", Name: "Fun", CategoryID: "fun", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(10000)},
		domain.Budget{ID: "save", Name: "Emergency", CategoryID: "save", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Direction: domain.DirectionSave, Limit: usd(20000)},
		domain.Budget{ID: "gym", Name: "Watch gym", CategoryID: "gym", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, TrackingOnly: true, Limit: usd(10000)},
	)

	s := open(t, app, api, "/budgets?open=adjust")
	s.WaitFor("current total with saving budget and without tracking-only", has(s, "4 budgets come to $2,100 a month right now."))
	enter(s, "Change by", "-10")
	s.WaitFor("updated total matching count and starting sum", has(s, "4 budgets go from $2,100 to $1,890 together."))
}
