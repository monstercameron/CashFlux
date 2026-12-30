// SPDX-License-Identifier: MIT

package budgets_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestWholeWithSinkingFundsAndWeeklyCarry(t *testing.T) {
	weekly := limit("week", 5000)
	weekly.Period = domain.PeriodWeekly
	weekly.Rollover = true
	weekly.PeriodBoosts = map[string]int64{"2026-03-01": 1000, "2026-03-15": 500}
	f, api := small(t, weekly, limit("food", 10000))
	dueDate := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{
			ID: "sf-ok", Name: "Roof", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
			IsSinkingFund: true, TargetAmount: usd(60000), TargetDate: dueDate,
		},
		domain.Goal{
			ID: "sf-miss", Name: "Trip", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
			IsSinkingFund: true, TargetAmount: money.New(40000, "PLN"), TargetDate: dueDate,
		},
		domain.Goal{
			ID: "sf-arch", Name: "Old", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
			IsSinkingFund: true, Archived: true, TargetAmount: usd(10000), TargetDate: dueDate,
		},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		spend("w1", "week", date(2, 20), 2000),
		spend("w2", "week", date(3, 17), 6000),
		spend("f1", "food", date(3, 16), 8000), spend("f2", "food", date(3, 17), 10000),
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		due("food", date(3, 25), 5000),
		domain.Recurring{
			ID: "bill-yearly", Label: "Annual", CategoryID: "food", AccountID: "checking",
			Amount: usd(-12000), Cadence: domain.CadenceYearly, NextDue: date(12, 31), SmoothIntoBudgets: true,
		},
	)
	p := page(t, api, monthView(time.March, ""))
	if p.Whole == nil {
		t.Fatal("expected Whole summary")
	}
	if !p.Whole.Limit.Amount.IsPositive() || p.Funds.Amount.Amount <= 0 {
		t.Errorf("unexpected totals: Whole.Limit=%v Funds=%v", p.Whole.Limit, p.Funds)
	}
	if len(p.Funds.Missing) != 1 || p.Funds.Missing[0] != "PLN" {
		t.Errorf("Funds.Missing = %v, want [PLN]", p.Funds.Missing)
	}
	if p.Whole.Standing != budgets.ShortForBills && p.Whole.Standing != budgets.OverLimit && p.Whole.Standing != budgets.HeadingOver {
		t.Errorf("unexpected Whole.Standing = %q (Limit=%v Spent=%v Left=%v Bills=%v)",
			p.Whole.Standing, p.Whole.Limit, p.Whole.Spent, p.Whole.Left, p.Whole.Bills)
	}
	if p.Whole.RunsOut.IsZero() {
		t.Errorf("expected non-zero RunsOut when standing is %q", p.Whole.Standing)
	}
}

func TestSetFlexAmountAndUnratedSinkingFund(t *testing.T) {
	f, api := small(t, limit("food", 10000))
	if _, err := api.SetFlexAmount(t.Context(), budgets.FlexAmount{Amount: usd(25000), Day: date(3, 18), ForGood: true}); err != nil {
		t.Fatalf("SetFlexAmount set: %v", err)
	}
	if _, err := api.SetFlexAmount(t.Context(), budgets.FlexAmount{Amount: usd(18000), Day: date(3, 18), ForGood: false}); err != nil {
		t.Fatalf("SetFlexAmount month override: %v", err)
	}
	if _, err := api.SetFlexAmount(t.Context(), budgets.FlexAmount{Amount: usd(0), Day: date(3, 18), ForGood: true}); err != nil {
		t.Fatalf("SetFlexAmount clear: %v", err)
	}
	if _, err := api.SetFlexAmount(t.Context(), budgets.FlexAmount{Amount: usd(-100), Day: date(3, 18)}); err == nil {
		t.Fatal("expected negative SetFlexAmount to fail")
	}
	if _, err := api.SetFlexAmount(t.Context(), budgets.FlexAmount{Amount: money.New(100, "EUR"), Day: date(3, 18)}); err == nil {
		t.Fatal("expected wrong-currency SetFlexAmount to fail")
	}
	if _, err := api.SetMethod(t.Context(), budgets.Flex); err != nil {
		t.Fatalf("SetMethod flex: %v", err)
	}
	pFlex := page(t, api, monthView(time.March, ""))
	if pFlex.Pool == nil {
		t.Fatal("expected Pool when method is Flex")
	}
	if _, err := api.SetMethod(t.Context(), budgets.Envelope); err != nil {
		t.Fatalf("SetMethod envelopes: %v", err)
	}
	if _, err := api.SetMethod(t.Context(), budgets.ZeroBased); err != nil {
		t.Fatalf("SetMethod zero-based: %v", err)
	}
	if !stored(t, f, "food").RolloverStart.Equal(date(3, 1)) {
		t.Errorf("expected RolloverStart=2026-03-01 after switching to zero-based, got %v", stored(t, f, "food").RolloverStart)
	}
	if _, err := api.SetMethod(t.Context(), budgets.Method("invalid")); err == nil {
		t.Fatal("expected invalid SetMethod to fail")
	}
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{
			ID: "sf-no-rate", Name: "Vacation", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
			IsSinkingFund: true, TargetAmount: money.New(30000, "PLN"), TargetDate: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC),
			CurrentAmount: money.New(5000, "CHF"),
		},
	)
	p := page(t, api, monthView(time.March, ""))
	if len(p.Funds.Missing) == 0 {
		t.Errorf("expected missing currencies for unrated sinking fund, got %+v", p.Funds)
	}
}

func TestSpreadSavingsValidationAndSplit(t *testing.T) {
	f, api := small(t, limit("food", 10000))
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "sav1", Name: "Sav1", Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeSavings},
		domain.Account{ID: "sav2", Name: "Sav2", Currency: "EUR", Class: domain.ClassAsset, Type: domain.TypeSavings},
	)
	if _, err := api.SpreadSavings(t.Context(), budgets.Spread{
		Amount:   usd(1000),
		Accounts: []budgets.MonthlySavings{{AccountID: "sav1", Amount: usd(0)}, {AccountID: "sav2", Amount: money.New(0, "EUR")}},
	}); err != nil {
		t.Fatalf("SpreadSavings valid: %v", err)
	}
	if _, err := api.SpreadSavings(t.Context(), budgets.Spread{
		Amount:   usd(0),
		Accounts: []budgets.MonthlySavings{{AccountID: "sav1", Amount: usd(500)}},
	}); err == nil {
		t.Fatal("expected zero SpreadSavings to fail")
	}
	if _, err := api.SpreadSavings(t.Context(), budgets.Spread{
		Amount:   usd(500),
		Accounts: []budgets.MonthlySavings{{AccountID: "sav1", Amount: usd(0)}},
	}); err == nil {
		t.Fatal("expected stale amount SpreadSavings to fail with conflict")
	}
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "sav-pln", Name: "Zloty", Currency: "PLN", Class: domain.ClassAsset, Type: domain.TypeSavings},
	)
	if _, err := api.SpreadSavings(t.Context(), budgets.Spread{
		Amount:   usd(500),
		Accounts: []budgets.MonthlySavings{{AccountID: "sav-pln", Amount: money.New(0, "PLN")}},
	}); err == nil {
		t.Fatal("expected unrated-only SpreadSavings to fail")
	}
	if _, err := api.SpreadSavings(t.Context(), budgets.Spread{
		Amount:   usd(1000),
		Accounts: []budgets.MonthlySavings{{AccountID: "sav1", Amount: usd(500)}, {AccountID: "sav1", Amount: usd(500)}},
	}); err == nil {
		t.Fatal("expected duplicate account in SpreadSavings to fail instead of losing half the spread")
	}
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{ID: "g-fin", Name: "Car", OwnerID: budgets.Shared, Scope: domain.ScopeShared, TargetAmount: usd(50000)},
		domain.Goal{ID: "g-habit", Name: "Run", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Kind: domain.GoalKindHabit, HabitTarget: 10},
	)
	if _, err := api.MatchGoal(t.Context(), "g-fin", usd(2500)); err != nil {
		t.Fatalf("MatchGoal valid: %v", err)
	}
	if _, err := api.MatchGoal(t.Context(), "g-habit", usd(100)); err == nil {
		t.Fatal("expected habit MatchGoal to fail")
	}
}

func TestYearListsUnratedAheadCurrencies(t *testing.T) {
	f, api := small(t, limit("food", 10000))
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{
			ID: "b-pln", Label: "Warsaw", AccountID: "checking", CategoryID: "food",
			Amount: money.New(-5000, "PLN"), Cadence: domain.CadenceMonthly, NextDue: date(4, 1),
		},
		// No budget counts this one, so the year needs no rate for it.
		domain.Recurring{ID: "b-huf", Label: "Budapest", AccountID: "checking", Amount: money.New(-5000, "HUF"), Cadence: domain.CadenceMonthly, NextDue: date(4, 1)},
	)
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{
			ID: "g-chf", Name: "Alps", CategoryID: "food", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
			TargetAmount: money.New(20000, "CHF"), TargetDate: date(10, 1),
		},
	)
	got, err := api.Year(t.Context(), 2026, "")
	if err != nil {
		t.Fatalf("Year: %v", err)
	}
	if !slices.Equal(got.Missing, []string{"CHF", "PLN"}) {
		t.Fatalf("Year.Missing = %v, want [CHF PLN]", got.Missing)
	}
}

func TestWholeStandingAndBy(t *testing.T) {
	cases := []struct {
		name         string
		budgets      []domain.Budget
		txns         []domain.Transaction
		recurring    []domain.Recurring
		wantStanding budgets.Standing
		wantBy       int64
	}{
		{
			name:         "missing rate marks whole unknown",
			budgets:      []domain.Budget{limit("food", 10000), {ID: "zloty", Limit: money.New(5000, "PLN")}},
			wantStanding: budgets.Unknown,
			wantBy:       0,
		},
		{
			name:         "short for bills sets Whole.By to shortfall",
			budgets:      []domain.Budget{limit("bills", 10000)},
			txns:         []domain.Transaction{spend("b1", "bills", date(3, 2), 7000)},
			recurring:    []domain.Recurring{due("bills", date(3, 25), 4500)},
			wantStanding: budgets.ShortForBills,
			wantBy:       1500,
		},
		{
			name:         "projected over sets Whole.Standing to HeadingOver",
			budgets:      []domain.Budget{limit("food", 10000)},
			txns:         []domain.Transaction{spend("f1", "food", date(3, 16), 3000), spend("f2", "food", date(3, 17), 4000)},
			wantStanding: budgets.HeadingOver,
			wantBy:       2098,
		},
		{
			name:         "near limit sets Whole.Standing to NearlyUsed",
			budgets:      []domain.Budget{limit("near", 10000)},
			txns:         []domain.Transaction{spend("n1", "near", date(3, 2), 8000)},
			recurring:    []domain.Recurring{due("near", date(3, 2), 8000)},
			wantStanding: budgets.NearlyUsed,
			wantBy:       0,
		},
		{
			name:         "over limit sets Whole.By to excess",
			budgets:      []domain.Budget{limit("over", 10000)},
			txns:         []domain.Transaction{spend("o1", "over", date(3, 2), 13500)},
			wantStanding: budgets.OverLimit,
			wantBy:       3500,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, api := small(t, tc.budgets...)
			if len(tc.txns) > 0 {
				kerneltest.Seed(t, f, kernel.Transactions, tc.txns...)
			}
			if len(tc.recurring) > 0 {
				kerneltest.Seed(t, f, kernel.Recurring, tc.recurring...)
			}
			billsPaid(t, f)
			p := page(t, api, monthView(time.March, ""))
			if p.Whole == nil {
				t.Fatal("expected Whole summary")
			}
			if p.Whole.Standing != tc.wantStanding {
				t.Errorf("Whole.Standing = %q, want %q (By=%d, Lasts=%v, EndsWith=%v, TooEarly=%v)",
					p.Whole.Standing, tc.wantStanding, p.Whole.By.Amount, p.Whole.Lasts, p.Whole.EndsWith, p.Whole.TooEarly)
			}
			if p.Whole.By.Amount != tc.wantBy {
				t.Errorf("Whole.By = %d, want %d", p.Whole.By.Amount, tc.wantBy)
			}
		})
	}
}

// Report R7-squad-2-7: A budget that only tracks has no limit, so it must have
// no pace overage, no concern, and standing "fine".
func TestTrackingOnlyBudgetHasNoPaceOrAlert(t *testing.T) {
	watch := limit("gym", 10000)
	watch.Name = "Watch gym"
	watch.TrackingOnly = true
	f, api := small(t, watch)
	kerneltest.Seed(t, f, kernel.Transactions, spend("g1", "gym", date(time.March, 10), 5000))
	p := page(t, api, monthView(time.March, ""))
	if len(p.Budgets) != 1 {
		t.Fatalf("got %d budgets, want 1", len(p.Budgets))
	}
	line := p.Budgets[0]
	if line.Standing != budgets.Fine {
		t.Errorf("Watch gym standing = %q, want %q", line.Standing, budgets.Fine)
	}
	if !line.ProjectedOver.IsZero() {
		t.Errorf("Watch gym ProjectedOver = %v, want $0", line.ProjectedOver)
	}
	if line.Group() == budgets.NeedsLook {
		t.Errorf("Watch gym Group = %q, must not need a look", line.Group())
	}
	for _, c := range p.Concerns {
		if c.BudgetID == "gym" {
			t.Errorf("Watch gym produced concern %+v, want none", c)
		}
	}
}
