// SPDX-License-Identifier: MIT

package budgets_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Report R7-S8-6: when only January budgets exist and today is December:
// 1. Page.StartsOn names Jan 1 so Budgets does not look empty.
// 2. Opening a future-starting budget's drawer from December reports Planned (not OverLimit).
// 3. Trying to add a second Groceries budget in December returns ProblemStartsLater (not ProblemFormulaName).
// 4. StartNow starts the January budgets in December and Undo puts them back on January 1.
func TestBudgetsStartingNextMonth(t *testing.T) {
	f := kerneltest.New(t)
	dec27 := time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC)
	dec1 := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	dec31 := time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC)
	jan1 := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	f.Clock.Set(dec27)

	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "groceries", Name: "Groceries", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: budgets.Shared},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "t1", AccountID: "chk", Date: dec27, Payee: "Kroger", CategoryID: "groceries", Amount: usd(-4520)},
	)

	api := budgets.New(f.Kernel)
	if _, err := api.Add(t.Context(), budgets.Draft{
		ID: "b-groc", Name: "Groceries", CategoryIDs: []string{"groceries"},
		OwnerID: budgets.Shared, Period: budgets.Monthly, Amount: usd(40000), Day: jan1,
	}); err != nil {
		t.Fatal(err)
	}

	// 1. December page reports StartsOn = Jan 1, 2027.
	p, err := api.Page(t.Context(), budgets.View{From: dec1, To: dec31})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Budgets) != 0 || !p.StartsOn.Equal(jan1) {
		t.Fatalf("Dec page: len(Budgets)=%d StartsOn=%v, want 0 and %v", len(p.Budgets), p.StartsOn, jan1)
	}

	// 2. Opening Groceries from December shows Planned ($400), NOT "$45.20 over".
	why, err := api.Why(t.Context(), "b-groc", dec27)
	if err != nil {
		t.Fatal(err)
	}
	if why.Line.Standing != budgets.Planned || why.Line.Limit != usd(40000) {
		t.Errorf("Why in Dec = standing:%s limit:%v, want planned / $400", why.Line.Standing, why.Line.Limit)
	}

	// 3. Adding a second Groceries budget for December names the future budget instead of formulaName.
	_, err = api.Add(t.Context(), budgets.Draft{
		ID: "b-groc-2", Name: "Groceries", CategoryIDs: []string{"groceries"},
		OwnerID: budgets.Shared, Period: budgets.Monthly, Amount: usd(40000), Day: dec27,
	})
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || len(invalid.Problems) == 0 || invalid.Problems[0].Code != budgets.ProblemStartsLater {
		t.Fatalf("duplicate future budget err = %v, want %s", err, budgets.ProblemStartsLater)
	}
	if invalid.Problems[0].Field != "categories" || len(invalid.Problems[0].Args) < 2 || invalid.Problems[0].Args[0] != "Groceries" {
		t.Errorf("problem = %+v, want field=categories naming Groceries", invalid.Problems[0])
	}
	if gotDay, ok := invalid.Problems[0].Args[1].(time.Time); !ok || !gotDay.Equal(jan1) {
		t.Errorf("problem date arg = %#v (%T), want time.Time %v", invalid.Problems[0].Args[1], invalid.Problems[0].Args[1], jan1)
	}

	// 4. StartNow brings the January budget (and any future LimitHistory) into December, and Undo restores January 1.
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "dining", Name: "Dining", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{
			ID: "b-dining", Name: "Dining", CategoryID: "dining", OwnerID: budgets.Shared,
			Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(20000),
			EffectiveFrom: jan1, LimitHistory: map[string]int64{"2027-01-01": 20000},
		},
	)
	// Proposal in December still evaluates without failing when budgets begin in January.
	if _, err := api.Proposal(t.Context(), budgets.PlanAsk{Day: dec1, Start: budgets.StartNow}); err != nil {
		t.Fatalf("Proposal in Dec with Jan budgets: %v", err)
	}
	rec, err := api.StartNow(t.Context(), dec1)
	if err != nil || !rec.Changed() {
		t.Fatalf("StartNow: rec=%+v err=%v", rec, err)
	}
	nowPage, err := api.Page(t.Context(), budgets.View{From: dec1, To: dec31})
	if err != nil {
		t.Fatal(err)
	}
	if len(nowPage.Budgets) != 2 {
		t.Fatalf("after StartNow: %+v", nowPage.Budgets)
	}
	if _, err := f.Undo(t.Context(), rec); err != nil {
		t.Fatal(err)
	}
	backPage, err := api.Page(t.Context(), budgets.View{From: dec1, To: dec31})
	if err != nil {
		t.Fatal(err)
	}
	if len(backPage.Budgets) != 0 || !backPage.StartsOn.Equal(jan1) {
		t.Errorf("after Undo: len=%d StartsOn=%v, want 0 and %v", len(backPage.Budgets), backPage.StartsOn, jan1)
	}
	// StartNow leaves already-active budgets (including zero EffectiveFrom) untouched and is a no-op on Jan.
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "misc", Name: "Misc", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
		ID: "b-misc", Name: "Misc", CategoryID: "misc", OwnerID: budgets.Shared,
		Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(5000),
	})
	if noop, err := api.StartNow(t.Context(), jan1); err != nil || noop.Changed() {
		t.Errorf("StartNow on already-started month: rec=%+v err=%v", noop, err)
	}
	// Proposal validates oversized Max ceiling with ProblemTooLarge (Part A M1).
	tooBig := money.New(money.MaxMinor+1, "USD")
	if _, err := api.Proposal(t.Context(), budgets.PlanAsk{Day: jan1, Start: budgets.StartNow, Max: &tooBig}); !errors.As(err, &invalid) || invalid.Problems[0].Code != budgets.ProblemTooLarge {
		t.Errorf("Proposal with oversized Max err = %v, want %s", err, budgets.ProblemTooLarge)
	}
}

// Report R7-S8-8: Page.Goals subtracts amounts already covered by linked savings accounts and
// saving budgets, honors member filters, skips inactive goals, and names missing FX rates.
func TestGoalNeedsCoversSavingsAccountsBudgetsMissingRatesAndMembers(t *testing.T) {
	f := kerneltest.New(t)
	dec1 := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	dec31 := time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC)
	f.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))

	kerneltest.Seed(t, f, kernel.Members,
		domain.Member{ID: "m1", Name: "Alice"},
		domain.Member{ID: "m2", Name: "Bob"},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "sav-cat", Name: "Emergency", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "sav-acct", Name: "High yield", Type: domain.TypeSavings, Currency: "USD", OwnerID: budgets.Shared, MonthlySavings: usd(4000)},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "b-sav", Name: "Emergency save", CategoryID: "sav-cat", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(3000), Direction: domain.DirectionSave, LinkedGoalID: "g-covered"},
	)
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{ID: "g-covered", Name: "Trip", OwnerID: budgets.Shared, AccountID: "sav-acct", TargetAmount: usd(100000), MonthlyContribution: usd(10000)},
		domain.Goal{ID: "g-bob", Name: "Bob bike", OwnerID: "m2", TargetAmount: usd(50000), MonthlyContribution: usd(5000)},
		domain.Goal{ID: "g-archived", Name: "Done", OwnerID: budgets.Shared, TargetAmount: usd(10000), MonthlyContribution: usd(1000), Archived: true},
		domain.Goal{ID: "g-nopart", Name: "Someday", OwnerID: budgets.Shared, TargetAmount: usd(10000)},
		domain.Goal{ID: "g-eur", Name: "Euro trip", OwnerID: budgets.Shared, TargetAmount: money.New(10000, "EUR"), MonthlyContribution: money.New(2000, "EUR")},
	)

	api := budgets.New(f.Kernel)
	p, err := api.Page(t.Context(), budgets.View{From: dec1, To: dec31, MemberID: "m1"})
	if err != nil {
		t.Fatal(err)
	}
	// g-covered asks $100 - $40 (savings account) - $30 (saving budget) = $30; g-bob excluded by m1; g-eur missing rate.
	if p.Goals.Amount != usd(3000) {
		t.Errorf("Goals.Amount = %v, want $30.00", p.Goals.Amount)
	}
	if len(p.Goals.Missing) != 1 || p.Goals.Missing[0] != "EUR" {
		t.Errorf("Goals.Missing = %v, want [EUR]", p.Goals.Missing)
	}
}

// A budget that begins in May gets no money for April, once or for good, from outside or from another budget, because no page would
// show it. In the week in which it begins it does, also for a day before that.
func TestNoMoneyBeforeABudgetBegins(t *testing.T) {
	late := limit("late", 10000)
	late.EffectiveFrom, late.RolloverStart = date(time.May, 6), date(time.May, 6)
	weekly := late
	weekly.ID, weekly.Period = "weekly", domain.PeriodWeekly
	f, api := small(t, late, weekly, limit("food", 10000))
	refused := func(what string, err error) {
		t.Helper()
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) || invalid.Problems[0].Code != budgets.ProblemNotBegun {
			t.Errorf("%s: got %v, want %s", what, err, budgets.ProblemNotBegun)
		}
	}
	before := f.Store.Dump()
	for _, id := range []string{"late", "weekly"} {
		for _, forGood := range []bool{false, true} {
			_, err := api.Raise(t.Context(), budgets.Raise{ID: id, Stamp: stamps(t, api)[id], Day: date(time.April, 30), Amount: usd(500), ForGood: forGood})
			refused(id+" is raised", err)
			_, err = api.Cover(t.Context(), budgets.Cover{Day: date(time.April, 30), ForGood: forGood, Moves: []budgets.Move{{ToID: id, Stamp: stamps(t, api)[id], From: map[string]money.Money{"food": usd(500)}}}})
			refused(id+" is covered", err)
		}
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Error("a refused change left something behind")
	}
	for id, day := range map[string]time.Time{"late": date(time.May, 2), "weekly": date(time.May, 4)} {
		if _, err := api.Raise(t.Context(), budgets.Raise{ID: id, Stamp: stamps(t, api)[id], Day: day, Amount: usd(500)}); err != nil {
			t.Errorf("%s is not raised on %s: %v", id, day, err)
		}
	}
}
