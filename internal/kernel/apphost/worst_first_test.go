// SPDX-License-Identifier: MIT

package apphost

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/tasksuggest"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// TestTheLargestAmountStandsFirst has four budgets that are over: House by $3,050, Books by €150, which are $165,
// Dining by $100 and Coffee by $50. By the part of their limit, and by name, the order would be another one. Of two
// overdrawn accounts the one that lacks $900 stands before the one that lacks $20.
func TestTheLargestAmountStandsFirst(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions, c.Invariants = reactions(), invariants() })
	edited(t, f.Kernel, func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.1})})
	})
	day := time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC)
	for id, balance := range map[string]int64{"a-small": -2_000, "b-large": -90_000, "bank": 5_000_000} {
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: id, Name: id, Type: domain.TypeChecking, Class: domain.ClassAsset,
			OwnerID: domain.GroupOwnerID, Currency: "USD", OpeningBalance: money.New(balance, "USD"), BalanceAsOf: day})
	}
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "euros", Name: "euros", Type: domain.TypeChecking, Class: domain.ClassAsset,
		OwnerID: domain.GroupOwnerID, Currency: "EUR", OpeningBalance: money.New(500_000, "EUR"), BalanceAsOf: day})
	for _, b := range []struct {
		id, account, code string
		limit, spent      int64
	}{{"books", "euros", "EUR", 10_000, 25_000}, {"coffee", "bank", "USD", 4_000, 9_000}, {"dining", "bank", "USD", 20_000, 30_000}, {"house", "bank", "USD", 600_000, 905_000}} {
		kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: b.id, Name: b.id, Kind: domain.KindExpense})
		kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: b.id, Name: b.id, CategoryID: b.id, OwnerID: domain.GroupOwnerID,
			Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(b.limit, b.code)})
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: b.id, AccountID: b.account, CategoryID: b.id, Payee: b.id, Date: day, Amount: money.New(-b.spent, b.code)})
	}
	want := []string{"house", "books", "dining", "coffee"}
	check := func(where string, got, want []string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", where, got, want)
		}
	}

	home := answered(dashboard.New(f.Kernel).Page(t.Context(), dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileBudgets: nil}}))(t)
	needs := map[dashboard.NeedKind][]string{}
	for _, need := range home.Needs {
		needs[need.Kind] = append(needs[need.Kind], need.RecordID)
	}
	check("Home, what needs a look", needs[dashboard.NeedOver], want)
	check("Home, overdrawn accounts", needs[dashboard.NeedOverdrawn], []string{"b-large", "a-small"})
	var tile, page, suggested []string
	for _, row := range home.Tiles.Budgets.Rows {
		tile = append(tile, row.ID)
	}
	check("Home, the tile of budgets", tile, want)

	for _, line := range answered(budgets.New(f.Kernel).Page(t.Context(), budgets.View{}))(t).Budgets {
		page = append(page, line.ID)
	}
	check("Budgets", page, want)

	alerts := map[notifications.Kind][]string{}
	answered(notifications.New(f.Kernel).Check(t.Context()))(t)
	for _, entry := range answered(notifications.New(f.Kernel).Alerts(t.Context(), notifications.View{}))(t).Groups[0].Entries {
		alerts[entry.Kind] = append(alerts[entry.Kind], entry.Alerts[0].About.ID)
	}
	check("Notifications, budgets", alerts[notifications.BudgetOver], want)
	check("Notifications, overdrawn accounts", alerts[notifications.Overdrawn], []string{"b-large", "a-small"})

	for _, s := range answered(tasks.New(f.Kernel).Suggestions(t.Context()))(t) {
		if s.Kind == tasksuggest.KindOverspentBudget {
			suggested = append(suggested, s.Link.ID)
		}
	}
	check("To-do, at most three suggestions", suggested, want[:3])
}
