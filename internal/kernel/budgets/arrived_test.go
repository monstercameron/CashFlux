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

// Money that waits in an account whose currency has no rate is named and not added.
func TestWaitingSavingNamesARateThatIsMissing(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "yen", Name: "Yen", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "JPY", OwnerID: budgets.Shared, MonthlySavings: money.New(5000, "JPY")})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "in", AccountID: "yen", Date: date(time.March, 10), Amount: money.New(4000, "JPY")})
	got := page(t, budgets.New(f.Kernel), monthView(time.March, "")).Waiting
	if !got.Amount.IsZero() || len(got.Missing) != 1 || got.Missing[0] != "JPY" {
		t.Errorf("waiting is %+v, want the yen named", got)
	}
}

// Olga saves €100 a month for a trip, and the household puts $50 a month aside for a bike with a saving budget.
// What has arrived is taken off in the currency of the household. Money that is set aside for any goal in the
// same account does not wait, and neither do a corrected balance and money that a shop gave back.
func TestSavingThatArrivesInAnotherCurrency(t *testing.T) {
	f := kerneltest.New(t)
	setRate(t, f, "EUR", 2)
	euro := func(minor int64) money.Money { return money.New(minor, "EUR") }
	account := func(id, code string, monthly money.Money) domain.Account {
		return domain.Account{ID: id, Name: id, Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: code, OwnerID: budgets.Shared, MonthlySavings: monthly}
	}
	kerneltest.Seed(t, f, kernel.Accounts, account("euros", "EUR", euro(10000)), account("jar", "USD", money.Money{}),
		domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, OpeningBalance: usd(900000)})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "bike", Name: "Bike", Kind: domain.KindExpense})
	goal := func(id, account string, target, monthly money.Money) domain.Goal {
		return domain.Goal{ID: id, Name: id, OwnerID: budgets.Shared, Scope: domain.ScopeShared, AccountID: account, TargetAmount: target, MonthlyContribution: monthly}
	}
	kerneltest.Seed(t, f, kernel.Goals, goal("trip", "euros", euro(500000), euro(15000)), goal("bike", "", usd(90000), usd(8000)))
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "bike", Name: "Bike", CategoryID: "bike", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(5000), Direction: domain.DirectionSave, LinkedGoalID: "bike"})
	api := budgets.New(f.Kernel)
	want := func(when string, asks, waiting int64) {
		t.Helper()
		got := page(t, api, monthView(time.March, ""))
		if got.Goals.Amount != usd(asks) || got.Waiting.Amount != usd(waiting) {
			t.Errorf("%s: goals ask for %v and %v waits, want %v and %v", when, got.Goals.Amount, got.Waiting.Amount, usd(asks), usd(waiting))
		}
	}
	want("nothing has arrived", 10000+3000, 0) // €150 less €100, and $80 less $50

	in := domain.Transaction{ID: "in", AccountID: "euros", Date: date(time.March, 4), Amount: euro(6000)}
	back := domain.Transaction{ID: "back", AccountID: "euros", Date: date(time.March, 5), Amount: euro(700), MoneyBack: true}
	corrected := domain.Transaction{ID: "corrected", AccountID: "euros", Date: date(time.March, 6), Amount: euro(300), BalanceCheckpointAt: date(time.March, 6)}
	kerneltest.Seed(t, f, kernel.Transactions, in, back, corrected)
	want("€60 have arrived", 22000+3000, 12000) // €40 are still to come

	putAside(t, f, "bike", date(time.March, 7), 2000)
	trip := goal("trip", "euros", euro(500000), euro(15000))
	trip.Allocations = []domain.GoalAllocation{{AccountID: "euros", Amount: euro(4000)}}
	trip.Contributions = []domain.GoalContribution{{Amount: euro(4000), AccountID: "euros", At: date(time.March, 8)}}
	kerneltest.Seed(t, f, kernel.Goals, trip)
	want("€40 of them are the trip's, and $20 for the bike wait in the jar", 14000+5000, 4000+2000)
}
