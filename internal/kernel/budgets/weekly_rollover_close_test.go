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

func TestWeeklyRolloverClosingAndPastDoNotMultiplyCarry(t *testing.T) {
	for _, tc := range []struct {
		name     string
		rollover bool
		method   string
	}{
		{"rollover", true, ""},
		{"envelope", false, "envelope"},
	} {
		t.Run(tc.name+"_unspent", func(t *testing.T) {
			f := kerneltest.New(t)
			f.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
			api := budgets.New(f.Kernel)
			kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense})
			kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared})
			kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
				ID: "b-fun", Name: "Fun", CategoryID: "fun", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
				Period: domain.PeriodWeekly, Limit: usd(10000), Rollover: tc.rollover, Methodology: tc.method,
				RolloverStart: time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC),
				EffectiveFrom: time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC),
			})
			// 4 weeks ending in Nov 2026 (Nov 1..8, 8..15, 15..22, 22..29), $100/wk, $0 spent:
			// Cumulative carry-out at end of week 4 is $400 (NOT $100+$200+$300+$400 = $1,000).
			cl, err := api.Closing(t.Context(), time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC), "")
			if err != nil {
				t.Fatal(err)
			}
			if cl.Left.Amount != usd(40000) || cl.OverTotal.Amount != usd(0) {
				t.Fatalf("Closing Left=%v Over=%v, want $400 / $0", cl.Left.Amount, cl.OverTotal.Amount)
			}
			nov := budgets.View{From: time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, time.November, 30, 0, 0, 0, 0, time.UTC)}
			pg := page(t, api, nov)
			if pg.Opening.Case != budgets.PastFine || pg.Opening.Amount.Amount != usd(40000) {
				t.Fatalf("openPast Opening=%q %v, want past-fine $400", pg.Opening.Case, pg.Opening.Amount.Amount)
			}
		})

		t.Run(tc.name+"_overspent_carries_once", func(t *testing.T) {
			f := kerneltest.New(t)
			f.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
			api := budgets.New(f.Kernel)
			kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense})
			kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared})
			kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
				ID: "b-fun", Name: "Fun", CategoryID: "fun", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
				Period: domain.PeriodWeekly, Limit: usd(10000), Rollover: tc.rollover, Methodology: tc.method,
				RolloverStart: time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC),
				EffectiveFrom: time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC),
			})
			// Spend $150 in week 1, $100 in weeks 2, 3, 4 -> net ending balance is -$50 (NOT -$200).
			kerneltest.Seed(t, f, kernel.Transactions,
				spend("t1", "fun", time.Date(2026, time.November, 3, 0, 0, 0, 0, time.UTC), 15000),
				spend("t2", "fun", time.Date(2026, time.November, 10, 0, 0, 0, 0, time.UTC), 10000),
				spend("t3", "fun", time.Date(2026, time.November, 17, 0, 0, 0, 0, time.UTC), 10000),
				spend("t4", "fun", time.Date(2026, time.November, 24, 0, 0, 0, 0, time.UTC), 10000),
			)
			cl, err := api.Closing(t.Context(), time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC), "")
			if err != nil {
				t.Fatal(err)
			}
			if cl.OverTotal.Amount != usd(5000) || cl.Left.Amount != usd(0) {
				t.Fatalf("Closing Over=%v Left=%v, want $50 / $0", cl.OverTotal.Amount, cl.Left.Amount)
			}
			nov := budgets.View{From: time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, time.November, 30, 0, 0, 0, 0, time.UTC)}
			pg := page(t, api, nov)
			if pg.Opening.Case != budgets.PastOver || pg.Opening.Amount.Amount != usd(5000) {
				t.Fatalf("openPast Opening=%q %v, want past-over $50", pg.Opening.Case, pg.Opening.Amount.Amount)
			}
		})
	}
}
