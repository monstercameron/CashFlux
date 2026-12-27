// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestMidPeriodSavingBudgetsMatchAcrossPageProposalAndYear(t *testing.T) {
	dec1 := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	dec15 := time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC)
	dec23 := time.Date(2026, time.December, 23, 0, 0, 0, 0, time.UTC)
	dec27 := time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC)
	decView := budgets.View{From: dec1, To: time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC)}

	f := kerneltest.New(t)
	f.Clock.Set(dec27)
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "trip", Name: "Trip", Kind: domain.KindExpense},
		domain.Category{ID: "rain", Name: "Rainy", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared,
	})
	kerneltest.Seed(t, f, kernel.Budgets,
		// Quarterly $920/qtr ($306.67/mo) starting Dec 15 (17/31 days) -> $168.17 in Dec.
		domain.Budget{
			ID: "b-trip", Name: "Trip save", CategoryID: "trip", Direction: domain.DirectionSave,
			OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodQuarterly, Limit: usd(92000),
			EffectiveFrom: dec15, LimitHistory: map[string]int64{"2026-12-15": 92000},
		},
		// Weekly $140/wk ($606.67/mo) starting Dec 23 (9/31 days) -> $176.13 in Dec.
		domain.Budget{
			ID: "b-rain", Name: "Rainy save", CategoryID: "rain", Direction: domain.DirectionSave,
			OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodWeekly, Limit: usd(14000),
			EffectiveFrom: dec23, LimitHistory: map[string]int64{"2026-12-23": 14000},
		},
	)
	savePrefs(t, f, `{"budgetIncomeMode":"fixed","monthlyIncomeMinor":500000}`)

	wantSaved := usd(16817 + 17613) // $344.30

	pg := page(t, api, decView)
	if pg.Saved.Amount != wantSaved {
		t.Errorf("Page.Saved = %v, want %v ($168.17 quarterly + $176.13 weekly)", pg.Saved.Amount, wantSaved)
	}
	if pg.Budgeted.Amount != wantSaved {
		t.Errorf("Page.Budgeted = %v, want %v", pg.Budgeted.Amount, wantSaved)
	}
	prop, err := api.Proposal(t.Context(), budgets.PlanAsk{Day: dec1, Start: budgets.StartNow})
	if err != nil {
		t.Fatal(err)
	}
	if prop.Total.Amount != wantSaved {
		t.Errorf("Proposal.Total = %v, want %v (must match Page.Saved)", prop.Total.Amount, wantSaved)
	}
	yr, err := api.Year(t.Context(), 2026, "")
	if err != nil {
		t.Fatal(err)
	}
	var yrDec int64
	for _, b := range yr.Budgets {
		yrDec += b.Months[11].Planned.Amount
	}
	if usd(yrDec) != wantSaved {
		t.Errorf("Year December saving plans = %v, want %v", usd(yrDec), wantSaved)
	}
}
