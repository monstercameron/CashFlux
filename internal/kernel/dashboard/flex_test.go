// SPDX-License-Identifier: MIT

package dashboard_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// In the flex method the everyday amount is the one budget that Home shows, whatever the single budgets say. A
// payment that names no shop is listed with its description.
func TestBudgetsTileShowsTheEverydayAmount(t *testing.T) {
	f, api := sample(t)
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "food-budget", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(1_00)})
	unnamed := entry("unnamed", time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC), -40_00, "food")
	unnamed.Payee, unnamed.Desc = "", "Market stall"
	kerneltest.Seed(t, f, kernel.Transactions, unnamed)
	before := home(t, api, "", dashboard.TileBudgets).Tiles.Budgets
	if before.Everyday || len(before.Rows) == 0 || before.Rows[0].ID == budgeting.EverydayID {
		t.Fatalf("without the flex method Home shows %+v", before)
	}
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.flex", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		s, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		s.BudgetMethodology, s.FlexBudget = string(budgeting.MethodFlex), 5000_00
		return kernel.PutSettings(tx, s)
	}}); err != nil {
		t.Fatal(err)
	}
	tiles := home(t, api, "", dashboard.TileBudgets, dashboard.TileRecent).Tiles
	got := tiles.Budgets
	if !got.Everyday || got.Total != 1 || got.Fine != 1 || len(got.Rows) != 1 {
		t.Fatalf("Home shows %+v", got)
	}
	if row := got.Rows[0]; row.ID != budgeting.EverydayID || row.Limit != usd(5000_00) || row.Spent.Amount < 40_00 {
		t.Errorf("the everyday amount is %+v", row)
	}
	named := false
	for _, row := range tiles.Recent {
		named = named || row.ID == "unnamed" && row.Name == "Market stall"
	}
	if !named {
		t.Errorf("the payment without a shop is missing from %+v", tiles.Recent)
	}
}
