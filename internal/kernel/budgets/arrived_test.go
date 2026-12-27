// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The trip needs $500 this month. The plan puts $300 into the savings account for it, and a saving budget of
// $100 goes there or into another account. The row takes off only what is still to come.
func TestGoalsAskForWhatPlannedSavingWillNotBring(t *testing.T) {
	type step struct {
		amount int64 // moved to the account on 10 March
		to     string
		budget bool // counted by the saving budget
	}
	for _, tt := range []struct {
		name          string
		steps         []step
		given         int64 // then set aside for the trip
		asks, waiting int64
	}{
		{"nothing has arrived", nil, 0, 10000, 0},
		{"a part has arrived", []step{{12000, "savings", false}}, 0, 22000, 12000},
		{"and is the trip's", []step{{12000, "savings", false}}, 12000, 10000, 0},
		{"all of the account's has arrived", []step{{30000, "savings", false}}, 0, 40000, 30000},
		{"and is the trip's now", []step{{30000, "savings", false}}, 30000, 10000, 0},
		{"more than planned", []step{{70000, "savings", false}}, 0, 50000, 70000},
		{"one payment for both plans counts once", []step{{10000, "savings", true}}, 0, 20000, 10000},
		{"the budget's went elsewhere", []step{{10000, "other", true}}, 0, 20000, 10000},
		{"both have arrived", []step{{30000, "savings", false}, {10000, "other", true}}, 0, 50000, 40000},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := kerneltest.New(t)
			account := func(id string, kind domain.AccountType, opening, monthly int64) domain.Account {
				return domain.Account{ID: id, Name: id, Type: kind, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, OpeningBalance: usd(opening), MonthlySavings: usd(monthly)}
			}
			kerneltest.Seed(t, f, kernel.Accounts, account("checking", domain.TypeChecking, 900000, 0), account("savings", domain.TypeSavings, 0, 30000), account("other", domain.TypeSavings, 0, 0))
			kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "trip", Name: "Trip", Kind: domain.KindExpense})
			kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", OwnerID: budgets.Shared, Scope: domain.ScopeShared, AccountID: "savings", TargetAmount: usd(600000), MonthlyContribution: usd(50000)})
			kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "trip", Name: "Trip", CategoryID: "trip", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(10000), Direction: domain.DirectionSave, LinkedGoalID: "trip"})
			for i, s := range tt.steps {
				id, category := string(rune('a'+i)), ""
				if s.budget {
					category = "trip"
				}
				day := date(time.March, 10)
				kerneltest.Seed(t, f, kernel.Transactions,
					domain.Transaction{ID: id + "-out", AccountID: "checking", TransferAccountID: s.to, CategoryID: category, Date: day, Amount: usd(-s.amount)},
					domain.Transaction{ID: id + "-in", AccountID: s.to, TransferAccountID: "checking", Date: day, Amount: usd(s.amount)})
			}
			// What does not count: last month, a day ahead, and a corrected balance.
			kerneltest.Seed(t, f, kernel.Transactions,
				domain.Transaction{ID: "before", AccountID: "savings", Date: date(time.February, 27), Amount: usd(1111)},
				domain.Transaction{ID: "ahead", AccountID: "savings", Date: date(time.March, 25), Amount: usd(2222)})
			api := budgets.New(f.Kernel)
			if tt.given > 0 {
				amount := usd(tt.given)
				if _, err := goals.New(f.Kernel).SetAside(t.Context(), goals.SetAside{ID: "give", GoalID: "trip", AccountID: "savings", Amount: &amount}); err != nil {
					t.Fatal(err)
				}
			}
			got := page(t, api, monthView(time.March, ""))
			if got.Goals.Amount != usd(tt.asks) || got.Waiting.Amount != usd(tt.waiting) {
				t.Errorf("goals ask for %v and %v waits, want %v and %v", got.Goals.Amount, got.Waiting.Amount, usd(tt.asks), usd(tt.waiting))
			}
		})
	}
}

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
