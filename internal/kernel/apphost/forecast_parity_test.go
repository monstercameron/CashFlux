// SPDX-License-Identifier: MIT

package apphost_test

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// TestHomeForecastMatchesPlanningCash checks that Home's 30/60/90-day cash forecast uses the same
// dues.Book.Forecast rule as Planning.Cash, including recurring bills without an account and debt
// minimum payments.
func TestHomeForecastMatchesPlanningCash(t *testing.T) {
	forecastView := dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileForecast: {}}}

	t.Run("NoAccountBill", func(t *testing.T) {
		app, err := appstate.New(io.Discard, false)
		if err != nil {
			t.Fatalf("appstate.New: %v", err)
		}
		now := time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
		app.SetClock(func() time.Time { return now })
		app.SetActiveRoleFunc(func() domain.MemberRole { return domain.RoleOwner })
		host, err := apphost.New(app, apphost.Options{Device: new(household.Memory)})
		if err != nil {
			t.Fatalf("apphost.New: %v", err)
		}
		ctx := context.Background()
		if _, err := host.Accounts.Add(ctx, accounts.Draft{
			ID:      "a-chk",
			Details: accountedit.Details{Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID},
			Start:   &accounts.Start{Amount: money.New(2000_00, "USD")},
		}); err != nil {
			t.Fatalf("Accounts.Add: %v", err)
		}
		if _, err := host.Categories.Add(ctx, categories.Draft{ID: "c-rent", Name: "Rent", Kind: categories.Spending}); err != nil {
			t.Fatalf("Categories.Add: %v", err)
		}
		if _, err := host.Recurring.Add(ctx, recurring.Draft{
			ID: "r-rent", Name: "Rent", Amount: money.New(-1500_00, "USD"),
			Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 3, 25, 0, 0, 0, 0, time.UTC), CategoryID: "c-rent",
		}); err != nil {
			t.Fatalf("Recurring.Add: %v", err)
		}
		dp, err := host.Dashboard.Page(ctx, forecastView)
		if err != nil {
			t.Fatalf("Dashboard.Page: %v", err)
		}
		for _, step := range []struct {
			days int
			got  money.Money
		}{{30, dp.Tiles.Forecast.In30.Amount}, {60, dp.Tiles.Forecast.In60.Amount}, {90, dp.Tiles.Forecast.In90.Amount}} {
			pc, err := host.Planning.Cash(ctx, step.days)
			if err != nil {
				t.Fatalf("Planning.Cash(%d): %v", step.days, err)
			}
			if pc.End != step.got {
				t.Errorf("%d days: Planning.Cash.End=%v != Dashboard.Forecast=%v", step.days, pc.End, step.got)
			}
		}
	})

	t.Run("DebtMinimumPayment", func(t *testing.T) {
		app, err := appstate.New(io.Discard, false)
		if err != nil {
			t.Fatalf("appstate.New: %v", err)
		}
		now := time.Date(2026, 3, 20, 12, 0, 0, 0, time.UTC)
		app.SetClock(func() time.Time { return now })
		app.SetActiveRoleFunc(func() domain.MemberRole { return domain.RoleOwner })
		host, err := apphost.New(app, apphost.Options{Device: new(household.Memory)})
		if err != nil {
			t.Fatalf("apphost.New: %v", err)
		}
		ctx := context.Background()
		if _, err := host.Accounts.Add(ctx, accounts.Draft{
			ID:      "a-chk",
			Details: accountedit.Details{Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID},
			Start:   &accounts.Start{Amount: money.New(2000_00, "USD")},
		}); err != nil {
			t.Fatalf("Accounts.Add checking: %v", err)
		}
		apr := 20.0
		if _, err := host.Accounts.Add(ctx, accounts.Draft{
			ID: "a-cc",
			Details: accountedit.Details{
				Name: "Visa", Type: domain.TypeCreditCard, Currency: "USD", OwnerID: domain.GroupOwnerID,
				APR: &apr, MinPayment: money.New(150_00, "USD"), DueDay: 25,
			},
			Start: &accounts.Start{Amount: money.New(1000_00, "USD"), Owed: true},
		}); err != nil {
			t.Fatalf("Accounts.Add visa: %v", err)
		}
		dp, err := host.Dashboard.Page(ctx, forecastView)
		if err != nil {
			t.Fatalf("Dashboard.Page: %v", err)
		}
		for _, step := range []struct {
			days int
			got  money.Money
		}{{30, dp.Tiles.Forecast.In30.Amount}, {60, dp.Tiles.Forecast.In60.Amount}, {90, dp.Tiles.Forecast.In90.Amount}} {
			pc, err := host.Planning.Cash(ctx, step.days)
			if err != nil {
				t.Fatalf("Planning.Cash(%d): %v", step.days, err)
			}
			if pc.End != step.got {
				t.Errorf("%d days: Planning.Cash.End=%v != Dashboard.Forecast=%v", step.days, pc.End, step.got)
			}
		}
	})

	t.Run("SampleHousehold", func(t *testing.T) {
		app, err := appstate.New(io.Discard, true)
		if err != nil {
			t.Fatalf("appstate.New sample: %v", err)
		}
		now := time.Date(2026, 3, 28, 12, 0, 0, 0, time.UTC)
		app.SetClock(func() time.Time { return now })
		app.SetActiveRoleFunc(func() domain.MemberRole { return domain.RoleOwner })
		host, err := apphost.New(app, apphost.Options{Device: new(household.Memory)})
		if err != nil {
			t.Fatalf("apphost.New: %v", err)
		}
		ctx := context.Background()
		dp, err := host.Dashboard.Page(ctx, forecastView)
		if err != nil {
			t.Fatalf("Dashboard.Page: %v", err)
		}
		for _, step := range []struct {
			days int
			got  money.Money
		}{{30, dp.Tiles.Forecast.In30.Amount}, {60, dp.Tiles.Forecast.In60.Amount}, {90, dp.Tiles.Forecast.In90.Amount}} {
			pc, err := host.Planning.Cash(ctx, step.days)
			if err != nil {
				t.Fatalf("Planning.Cash(%d): %v", step.days, err)
			}
			if pc.End != step.got {
				t.Errorf("sample %d days: Planning.Cash.End=%v != Dashboard.Forecast=%v", step.days, pc.End, step.got)
			}
		}
	})
}
