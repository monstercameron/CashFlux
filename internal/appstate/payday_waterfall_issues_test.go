// SPDX-License-Identifier: MIT

package appstate

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reviewqueue"
)

func TestWaterfallExcludesFutureIncomeAndReportsSkippedGoals(t *testing.T) {
	app := newApp(t, false)
	now := time.Date(2026, time.November, 29, 0, 0, 0, 0, time.UTC)

	if err := app.PutAccount(domain.Account{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(500_000, "USD")}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutAccount(domain.Account{ID: "loan", Name: "Car Loan", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeLoan, LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OpeningBalance: money.New(-1_000_000, "USD")}); err != nil {
		t.Fatal(err)
	}
	// Past income + future-dated income (#61): only past income should land in WaterfallPlan.
	if err := app.PutTransaction(domain.Transaction{ID: "inc-now", AccountID: "chk", Desc: "Paycheck", Date: now.AddDate(0, 0, -2), Amount: money.New(100_000, "USD")}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutTransaction(domain.Transaction{ID: "inc-future", AccountID: "chk", Desc: "Future Paycheck", Date: now.AddDate(1, 0, 0), Amount: money.New(999_900, "USD")}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutGoal(domain.Goal{ID: "g-fund", Name: "Emergency", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, CurrentAmount: money.Zero("USD"), TargetAmount: money.New(500_000, "USD"), MonthlyContribution: money.New(50_000, "USD"), AccountID: "chk"}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutGoal(domain.Goal{ID: "g-loan", Name: "Pay Car Loan", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, CurrentAmount: money.Zero("USD"), TargetAmount: money.New(1_000_000, "USD"), MonthlyContribution: money.New(20_000, "USD"), AccountID: "loan"}); err != nil {
		t.Fatal(err)
	}

	p := app.WaterfallPlan(now)
	if p.IncomeMinor != 100_000 || p.IncomeCount != 1 {
		t.Fatalf("IncomeMinor=%d IncomeCount=%d, want 100000 and 1 (future income excluded)", p.IncomeMinor, p.IncomeCount)
	}
	if len(p.Skipped) != 1 || p.Skipped[0].GoalID != "g-loan" || p.Skipped[0].Reason != SkipLiabilityAccount {
		t.Fatalf("Skipped = %+v, want g-loan with SkipLiabilityAccount", p.Skipped)
	}
}

func TestGoalContributionDebitExcludedFromSpendingAndReviewQueue(t *testing.T) {
	app := newApp(t, false)
	if err := app.PutAccount(domain.Account{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(100_000, "USD")}); err != nil {
		t.Fatal(err)
	}
	g := domain.Goal{ID: "g1", Name: "Emergency", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, TargetAmount: money.New(500_000, "USD"), AccountID: "chk"}
	if err := app.PutGoal(g); err != nil {
		t.Fatal(err)
	}
	res, err := app.ContributeToGoalFrom(g, money.New(10_000, "USD"), true, "chk")
	if err != nil {
		t.Fatal(err)
	}
	tx, ok := app.TransactionByID(res.TransactionID)
	if !ok {
		t.Fatal("debit transaction not found")
	}
	if !tx.ExcludeFromReports {
		t.Fatal("goal contribution debit must set ExcludeFromReports=true (#73)")
	}
	if reviewqueue.Needs(tx) {
		t.Fatal("goal contribution debit must not enter review queue (#73)")
	}
}
