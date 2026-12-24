// SPDX-License-Identifier: MIT

package dashboard_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Regression test for #910: the dashboard's budgets tile must carry over what
// stayed in an envelope when the household uses the Envelope method, even when
// Budget.Rollover is false.
func TestDashboardBudgetsTileCarriesEnvelope(t *testing.T) {
	f, api := sample(t)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.envelope", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		s, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		s.BudgetMethodology = "envelope"
		return kernel.PutSettings(tx, s)
	}}); err != nil {
		t.Fatal(err)
	}
	thisMonth := time.Date(kerneltest.Now.Year(), kerneltest.Now.Month(), 1, 0, 0, 0, 0, time.UTC)
	prevMonth := thisMonth.AddDate(0, -1, 0)
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
		ID:            "food-env",
		Name:          "Food",
		CategoryID:    "food",
		Period:        domain.PeriodMonthly,
		Limit:         usd(10000),
		Rollover:      false,
		RolloverStart: prevMonth,
	})
	kerneltest.Seed(t, f, kernel.Transactions, entry("prev-food", prevMonth.AddDate(0, 0, 5), -4000, "food"))

	rows := home(t, api, "", dashboard.TileBudgets).Tiles.Budgets.Rows
	var found bool
	for _, row := range rows {
		if row.ID == "food-env" {
			found = true
			// Prev month: $100 limit - $40 spent = $60 carried -> this month limit is $160.
			if row.Limit.Amount != 16000 {
				t.Errorf("dashboard envelope limit = %d, want 16000 ($100 + $60 carried)", row.Limit.Amount)
			}
		}
	}
	if !found {
		t.Fatalf("food-env missing from dashboard budgets tile: %+v", rows)
	}
}
