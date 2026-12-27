// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestMidMonthBudgetProposalMatchesPageAfterSave(t *testing.T) {
	dec1 := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	dec15 := time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC)
	decView := budgets.View{From: dec1, To: time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC)}

	seed := func(t *testing.T) (*kerneltest.Fixture, budgets.API) {
		t.Helper()
		f := kerneltest.New(t)
		f.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
		api := budgets.New(f.Kernel)
		kerneltest.Seed(t, f, kernel.Categories,
			domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
			domain.Category{ID: "rent", Name: "Rent", Kind: domain.KindExpense, CategoryClass: domain.ClassFixed},
		)
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
			ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared,
		})
		kerneltest.Seed(t, f, kernel.Budgets,
			domain.Budget{
				ID: "b-food", Name: "Food", CategoryID: "food", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
				Period: domain.PeriodMonthly, Limit: usd(62000),
				EffectiveFrom: dec15, LimitHistory: map[string]int64{"2026-12-15": 62000},
			},
			domain.Budget{
				ID: "b-rent", Name: "Rent", CategoryID: "rent", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
				Period: domain.PeriodMonthly, Limit: usd(150000),
				EffectiveFrom: dec1, LimitHistory: map[string]int64{"2026-12-01": 150000},
			},
		)
		savePrefs(t, f, `{"budgetIncomeMode":"fixed","monthlyIncomeMinor":500000}`)
		return f, api
	}

	t.Run("mid-month budget cannot take rest and proposal matches saved page", func(t *testing.T) {
		f, api := seed(t)
		prop, err := api.Proposal(t.Context(), budgets.PlanAsk{Day: dec1, Start: budgets.StartNow, RestID: "b-food"})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range prop.Rows {
			if r.ID == "b-food" && r.CanTakeRest {
				t.Fatalf("mid-month budget b-food had CanTakeRest=true, want false")
			}
			if r.ID == "b-rent" && !r.CanTakeRest {
				t.Fatalf("full-month budget b-rent had CanTakeRest=false, want true")
			}
		}
		// Give rest to full-month b-rent and verify Proposal == saved Page == Undo.
		propRent, err := api.Proposal(t.Context(), budgets.PlanAsk{Day: dec1, Start: budgets.StartNow, RestID: "b-rent"})
		if err != nil {
			t.Fatal(err)
		}
		if propRent.Unassigned == nil || !propRent.Unassigned.IsZero() {
			t.Fatalf("Proposal(RestID=b-rent) Unassigned = %v, want $0", propRent.Unassigned)
		}
		before := page(t, api, decView)
		rec, err := api.SavePlan(t.Context(), propRent.Plan)
		if err != nil {
			t.Fatal(err)
		}
		after := page(t, api, decView)
		if after.Planned.Amount != propRent.Total.Amount || after.Unassigned == nil || !after.Unassigned.IsZero() {
			t.Fatalf("Page after SavePlan: Planned=%v Unassigned=%v, want Total=%v Unassigned=$0",
				after.Planned.Amount, after.Unassigned, propRent.Total.Amount)
		}
		if _, err := f.Undo(t.Context(), rec); err != nil {
			t.Fatal(err)
		}
		undone := page(t, api, decView)
		if undone.Planned.Amount != before.Planned.Amount {
			t.Fatalf("after Undo Planned=%v, want %v", undone.Planned.Amount, before.Planned.Amount)
		}
	})

	t.Run("50/30/20 split and Max ceiling match saved page with mid-month budget", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			ask  budgets.PlanAsk
		}{
			{"split_50_30_20", budgets.PlanAsk{Day: dec1, Start: budgets.StartSplit}},
			{"max_ceiling", budgets.PlanAsk{Day: dec1, Start: budgets.StartNow, Max: func() *money.Money { m := usd(100000); return &m }()}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				f, api := seed(t)
				prop, err := api.Proposal(t.Context(), tc.ask)
				if err != nil {
					t.Fatal(err)
				}
				if tc.ask.Max != nil && prop.Total.Amount.Amount > tc.ask.Max.Amount {
					t.Fatalf("Proposal Total=%v exceeds Max=%v", prop.Total.Amount, *tc.ask.Max)
				}
				rec, err := api.SavePlan(t.Context(), prop.Plan)
				if err != nil {
					t.Fatal(err)
				}
				after := page(t, api, decView)
				if after.Planned.Amount != prop.Total.Amount {
					t.Fatalf("%s: saved Page.Planned=%v != Proposal.Total=%v", tc.name, after.Planned.Amount, prop.Total.Amount)
				}
				if prop.Unassigned != nil && (after.Unassigned == nil || *after.Unassigned != *prop.Unassigned) {
					t.Fatalf("%s: saved Page.Unassigned=%v != Proposal.Unassigned=%v", tc.name, after.Unassigned, prop.Unassigned)
				}
				if _, err := f.Undo(t.Context(), rec); err != nil {
					t.Fatal(err)
				}
			})
		}
	})
}
