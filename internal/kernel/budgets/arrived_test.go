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

// Linked refunds (without the MoneyBack flag) and non-transfer deposits excluded from reports do not
// count as savings arrivals, while genuine savings transfers still count and partial linked refunds
// only leave the unrefunded excess.
func TestSavingsArrivalsSkipRefundsAndExcludedDeposits(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, OpeningBalance: usd(500000)},
		domain.Account{ID: "savings", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, MonthlySavings: usd(20000)},
	)
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{
		ID:                  "reserve",
		Name:                "Reserve",
		OwnerID:             budgets.Shared,
		Scope:               domain.ScopeShared,
		AccountID:           "savings",
		TargetAmount:        usd(200000),
		MonthlyContribution: usd(30000),
	})
	api := budgets.New(f.Kernel)
	want := func(label string, asks, waiting int64) {
		t.Helper()
		got := page(t, api, monthView(time.March, ""))
		if got.Goals.Amount != usd(asks) || got.Waiting.Amount != usd(waiting) {
			t.Errorf("%s: goals ask for %v and %v waits, want %v and %v", label, got.Goals.Amount, got.Waiting.Amount, usd(asks), usd(waiting))
		}
	}

	// Goal asks for $300/mo, account plans $200/mo -> $100 still needed beyond plan before arrivals.
	want("baseline", 10000, 0)

	purchaseFull := domain.Transaction{ID: "buy-full", AccountID: "checking", Date: date(time.March, 2), Amount: usd(-5000)}
	linkedRefund := domain.Transaction{ID: "ref-linked", AccountID: "savings", Date: date(time.March, 4), Amount: usd(5000)}
	flaggedRefund := domain.Transaction{ID: "ref-flagged", AccountID: "savings", Date: date(time.March, 5), Amount: usd(2500), MoneyBack: true}
	excludedDeposit := domain.Transaction{ID: "dep-excluded", AccountID: "savings", Date: date(time.March, 6), Amount: usd(4000), ExcludeFromReports: true}
	kerneltest.Seed(t, f, kernel.Transactions, purchaseFull, linkedRefund, flaggedRefund, excludedDeposit)
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{
		ID:     "link-full",
		Kind:   domain.TxnLinkRefundPair,
		TxnIDs: []string{"buy-full", "ref-linked"},
	})
	// Nothing valid has arrived: $200 still to come, so goal still needs $300 - $200 = $100, and $0 waits.
	want("linked-only refund, MoneyBack refund, and excluded deposit are skipped", 10000, 0)

	// Genuine savings transfer of $60 arrives (plus an excluded transfer leg of $10 -> $70 total).
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "tr-out-1", AccountID: "checking", TransferAccountID: "savings", TransferGroupID: "tr-1", Date: date(time.March, 8), Amount: usd(-6000)},
		domain.Transaction{ID: "tr-in-1", AccountID: "savings", TransferAccountID: "checking", TransferGroupID: "tr-1", Date: date(time.March, 8), Amount: usd(6000)},
		domain.Transaction{ID: "tr-out-2", AccountID: "checking", TransferAccountID: "savings", TransferGroupID: "tr-2", Date: date(time.March, 9), Amount: usd(-1000), ExcludeFromReports: true},
		domain.Transaction{ID: "tr-in-2", AccountID: "savings", TransferAccountID: "checking", TransferGroupID: "tr-2", Date: date(time.March, 9), Amount: usd(1000), ExcludeFromReports: true},
	)
	// $70 arrived -> $130 still to come -> goal needs $300 - $130 = $170, and $70 waits.
	want("genuine savings transfers still count", 17000, 7000)

	// Partial linked refund: $50 deposit linked to a $20 purchase leaves $30 excess counted as arrival.
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "buy-part", AccountID: "checking", Date: date(time.March, 10), Amount: usd(-2000)},
		domain.Transaction{ID: "ref-part", AccountID: "savings", Date: date(time.March, 11), Amount: usd(5000)},
	)
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{
		ID:     "link-part",
		Kind:   domain.TxnLinkRefundPair,
		TxnIDs: []string{"buy-part", "ref-part"},
	})
	// $70 + $30 = $100 arrived -> $100 still to come -> goal needs $300 - $100 = $200, and $100 waits.
	want("partial linked refund counts only unrefunded excess", 20000, 10000)
}
