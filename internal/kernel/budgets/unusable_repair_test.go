// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestUnusableBudgetCanBeRepairedAndDoesNotBlockMethodChange(t *testing.T) {
	cases := []struct {
		name string
		mod  func(*domain.Budget)
	}{
		{"bad period", func(b *domain.Budget) { b.Period = "fortnight" }},
		{"bad history period", func(b *domain.Budget) { b.PeriodHistory = map[string]domain.Period{"2026-05-01": "fortnight"} }},
		{"bad history period date", func(b *domain.Budget) { b.PeriodHistory = map[string]domain.Period{"2026-5-1": domain.PeriodWeekly} }},
		{"bad limit date", func(b *domain.Budget) { b.LimitHistory = map[string]int64{"May": 100} }},
		{"huge limit history", func(b *domain.Budget) { b.LimitHistory = map[string]int64{"2026-05-01": 9_000_000_000_000_000_000} }},
		{"huge limit", func(b *domain.Budget) { b.Limit.Amount = 9_000_000_000_000_000_000 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
			f := kerneltest.New(t)
			f.Clock.Set(now)
			api := budgets.New(f.Kernel)
			kerneltest.Seed(t, f, kernel.Categories,
				domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
				domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
			)
			kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared})
			bad := domain.Budget{ID: "fun", Name: "Fun", CategoryID: "fun", Period: domain.PeriodMonthly, Limit: usd(300_00), OwnerID: budgets.Shared, Scope: domain.ScopeShared, EffectiveFrom: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)}
			tc.mod(&bad)
			if budgeting.Unusable(bad) == nil {
				t.Fatalf("expected Unusable to report %s", tc.name)
			}
			kerneltest.Seed(t, f, kernel.Budgets,
				domain.Budget{ID: "food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(300_00), OwnerID: budgets.Shared, Scope: domain.ScopeShared, EffectiveFrom: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)},
				bad,
			)
			// Switching the household method must succeed despite one unreadable budget.
			if _, err := api.SetMethod(t.Context(), budgets.Envelope); err != nil {
				t.Fatalf("SetMethod(Envelope): %v", err)
			}
			fm, err := api.Form(t.Context(), "fun", time.Time{})
			if err != nil {
				t.Fatalf("Form: %v", err)
			}
			fm.Draft.Period, fm.Draft.Amount = budgets.Monthly, usd(300_00)
			if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
				t.Fatalf("Edit: %v", err)
			}
			p := page(t, api, carryMonthView(2026, 12, ""))
			got := line(t, p, "fun")
			if got.Unusable || got.Base != usd(300_00) {
				t.Errorf("after repair: unusable=%v base=%v limit=%v, want false and base $300.00", got.Unusable, got.Base, got.Limit)
			}
		})
	}
}
