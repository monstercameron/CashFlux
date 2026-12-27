// SPDX-License-Identifier: MIT

package budgets_test

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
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

	// 4. StartNow brings the January budget into December, and Undo restores January 1.
	rec, err := api.StartNow(t.Context(), dec1)
	if err != nil || !rec.Changed() {
		t.Fatalf("StartNow: rec=%+v err=%v", rec, err)
	}
	nowPage, err := api.Page(t.Context(), budgets.View{From: dec1, To: dec31})
	if err != nil {
		t.Fatal(err)
	}
	if len(nowPage.Budgets) != 1 || nowPage.Budgets[0].Limit != usd(40000) || nowPage.Budgets[0].Spent != usd(4520) {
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
}
