// SPDX-License-Identifier: MIT

package appstate

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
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

// The split of a payday names what Goals asks for this month: the growth the goal counts on is in it,
// what was set aside since the first is off it, and a goal that has its part is not named (#731).
func TestThePaydaySplitAsksForWhatGoalsAsksFor(t *testing.T) {
	now := time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct{ since, want int64 }{
		"nothing yet":    {0, 190184}, // $7,500 to $80,000 in 35 months at 5% a year: docs/adr/0002-money.md
		"a part of it":   {10_000, 180184},
		"all of it":      {190184, 0},
		"more than that": {200_000, 0},
	} {
		t.Run(name, func(t *testing.T) {
			app := newApp(t, false)
			if err := app.PutAccount(domain.Account{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(5_000_000, "USD")}); err != nil {
				t.Fatal(err)
			}
			if err := app.PutTransaction(domain.Transaction{ID: "pay", AccountID: "chk", Desc: "Paycheck", Date: now.AddDate(0, 0, -2), Amount: money.New(1_000_000, "USD")}); err != nil {
				t.Fatal(err)
			}
			house := domain.Goal{ID: "house", Name: "House", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, AccountID: "chk", CurrentAmount: money.Zero("USD"),
				TargetAmount: money.New(8_000_000, "USD"), TargetDate: time.Date(2029, time.February, 1, 0, 0, 0, 0, time.UTC), ExpectedReturnBips: 500,
				Allocations: []domain.GoalAllocation{{AccountID: "chk", Amount: money.New(750_000+tc.since, "USD")}}}
			if tc.since > 0 {
				house.Contributions = []domain.GoalContribution{{ID: "now", AccountID: "chk", Amount: money.New(tc.since, "USD"), At: now.AddDate(0, 0, -10)}}
			}
			if err := app.PutGoal(house); err != nil {
				t.Fatal(err)
			}
			p := app.WaterfallPlan(now)
			if tc.want == 0 {
				if len(p.Lines) != 0 || len(p.Skipped) != 0 || len(p.Shortfalls) != 0 {
					t.Errorf("it asks for no more, and the split says %+v", p)
				}
				return
			}
			if len(p.Lines) != 1 || p.Lines[0].AmountMinor != tc.want || p.RemainderMinor != 1_000_000-tc.want {
				t.Errorf("the split says %+v, want %d", p, tc.want)
			}
		})
	}
}
