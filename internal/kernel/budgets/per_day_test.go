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

// What a budget can spend each day leaves the money for its bills alone, as Whole.PerDay does.
func TestWhatABudgetHasEachDayLeavesItsBillsAlone(t *testing.T) {
	for _, c := range []struct {
		name              string
		limit, free, each int64
	}{{"some is free", 135000, 15000, 750}, {"all of it is for the bill", 120000, 0, 0}} {
		t.Run(c.name, func(t *testing.T) {
			f := kerneltest.New(t)
			f.Clock.Set(date(time.June, 11).Add(12 * time.Hour)) // 20 days with today
			kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense})
			kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
				Currency: "USD", OwnerID: budgets.Shared, Scope: domain.ScopeShared, OpeningBalance: usd(900000)})
			kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "home", Name: "Home", CategoryID: "home", OwnerID: budgets.Shared,
				Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(c.limit), EffectiveFrom: date(time.June, 1)})
			kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "rent", Label: "Rent", Amount: usd(-120000), Cadence: domain.CadenceMonthly,
				NextDue: date(time.June, 25), AccountID: "chk", CategoryID: "home", CreatedAt: date(time.June, 1)})
			page, err := budgets.New(f.Kernel).Page(t.Context(), budgets.View{From: date(time.June, 1), To: date(time.June, 30)})
			if err != nil {
				t.Fatal(err)
			}
			line := page.Budgets[0]
			t.Logf("standing %s, left %v, whole %v a day", line.Standing, line.LeftAfterTransfer(), page.Whole.PerDay)
			if line.Free != usd(c.free) || line.PerDay != usd(c.each) || page.Whole.PerDay != usd(c.each) {
				t.Errorf("free %v, %v a day, the whole %v a day; want %v and %v", line.Free, line.PerDay, page.Whole.PerDay, usd(c.free), usd(c.each))
			}
		})
	}
	t.Run("with spread bill set-aside", func(t *testing.T) {
		f := kerneltest.New(t)
		f.Clock.Set(date(time.June, 20).Add(12 * time.Hour)) // 11 days with today
		kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense})
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OwnerID: budgets.Shared, Scope: domain.ScopeShared, OpeningBalance: usd(900000)})
		kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "home", Name: "Home", CategoryID: "home", OwnerID: budgets.Shared,
			Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(20000), EffectiveFrom: date(time.June, 1)})
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "ins", Label: "Insurance", Amount: usd(-60000), Cadence: domain.CadenceYearly,
			NextDue: date(time.December, 15), AccountID: "chk", CategoryID: "home", SmoothIntoBudgets: true, CreatedAt: date(time.January, 1)})
		page, err := budgets.New(f.Kernel).Page(t.Context(), budgets.View{From: date(time.June, 1), To: date(time.June, 30)})
		if err != nil {
			t.Fatal(err)
		}
		line := page.Budgets[0]
		// ($200.00 - $50.00) / 11 days = $13.63 rounded toward zero.
		if line.Free != usd(15000) || line.PerDay != usd(1363) || page.Whole.PerDay != usd(1363) {
			t.Errorf("free %v, %v a day, whole %v a day; want $150.00 and $13.63", line.Free, line.PerDay, page.Whole.PerDay)
		}
	})
}
