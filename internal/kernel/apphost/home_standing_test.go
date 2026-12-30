// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Budgets says "$50.00 short for bills" and "$X over by the 31st". Home must not say that all budgets are on track.
func TestHomeSaysNotOnTrackWhenBudgetsNeedALook(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	for _, tt := range []struct {
		name string
		days []int
		bill int64
	}{{"short for bills", []int{2}, 80000}, {"heading over", []int{2, 3}, 0}} {
		t.Run(tt.name, func(t *testing.T) {
			now := day(time.March, 18).Add(12 * time.Hour)
			h, _, _ := openLoanApp(t, func() time.Time { return now }, []domain.Account{
				{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(500000)},
			}, nil, nil)
			if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				for _, id := range []string{"rent", "food"} {
					if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: id, Name: id, Kind: domain.KindExpense}); err != nil {
						return err
					}
				}
				if err := kernel.Put(tx, kernel.Budgets, domain.Budget{ID: "rent", Name: "rent", CategoryID: "rent", Period: domain.PeriodMonthly, Limit: usd(150000), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, EffectiveFrom: day(time.March, 1)}); err != nil {
					return err
				}
				if err := kernel.Put(tx, kernel.Budgets, domain.Budget{ID: "food", Name: "food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(50000), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, EffectiveFrom: day(time.March, 1)}); err != nil {
					return err
				}
				for i, d := range tt.days {
					if err := kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "rent" + string(rune('a'+i)), AccountID: "chk", CategoryID: "rent", Date: day(time.March, d), Amount: usd(-75000 / int64(len(tt.days)))}); err != nil {
						return err
					}
				}
				if tt.bill == 0 {
					if err := kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "more", AccountID: "chk", CategoryID: "rent", Date: day(time.March, 4), Amount: usd(-35000)}); err != nil {
						return err
					}
				} else {
					if err := kernel.Put(tx, kernel.Recurring, domain.Recurring{ID: "rent-bill", Label: "rent", Amount: usd(-tt.bill), Cadence: domain.CadenceMonthly, NextDue: day(time.March, 25), AccountID: "chk", CategoryID: "rent", CreatedAt: day(time.March, 1)}); err != nil {
						return err
					}
				}
				return nil
			}}); err != nil {
				t.Fatal(err)
			}
			bPage, err := h.Budgets.Page(t.Context(), budgets.View{From: day(time.March, 1), To: day(time.March, 31)})
			if err != nil {
				t.Fatal(err)
			}
			var row budgets.Line
			for _, l := range bPage.Budgets {
				if l.ID == "rent" {
					row = l
				}
			}
			home, err := dashboard.New(h.Kernel).Page(t.Context(), dashboard.View{})
			if err != nil {
				t.Fatal(err)
			}
			b := home.Tiles.Budgets
			t.Logf("Budgets: %s by %v (%s). Home: %d over, %d look, %d near, %d fine of %d", row.Standing, row.By, row.Group(), b.Over, b.Look, b.Near, b.Fine, b.Total)
			if row.Group() == budgets.NeedsLook && b.Fine == b.Total {
				t.Errorf("Budgets: %s by %v; Home: all %d are on track", row.Standing, row.By, b.Total)
			}
			if b.Look != 1 || b.Fine != 1 {
				t.Errorf("Home: got %d look, %d fine; want 1 look, 1 fine", b.Look, b.Fine)
			}
		})
	}
}
