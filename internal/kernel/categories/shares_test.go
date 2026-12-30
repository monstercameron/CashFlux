// SPDX-License-Identifier: MIT

package categories_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func bySize(t *testing.T, api categories.API) categories.Page {
	t.Helper()
	return must[categories.Page](t)(api.Page(t.Context(), categories.View{}))
}

func parts(c categories.Category) string {
	var out []string
	for _, p := range c.Parts {
		out = append(out, fmt.Sprintf("%s %d%% %d", p.Name, p.Percent, p.Total.Amount.Amount))
	}
	return strings.Join(out, ", ")
}

func TestShares(t *testing.T) {
	_, api := household(t)
	p := bySize(t, api)
	if got := tree(p.Spending.Categories); got != "Food(Eating out(Business meals) Groceries) Gifts Rent" {
		t.Errorf("got %s", got)
	}
	// 86.40 of 87.40, of which 60.00, 26.00 and 0.40.
	food := find(t, p, "food")
	if food.Percent != 99 || parts(food) != "Food 0% 40, Eating out 69% 6000, Groceries 30% 2600" {
		t.Errorf("Food is %d%%: %s", food.Percent, parts(food))
	}
	if shop := find(t, p, "shop"); shop.Percent != 30 || shop.Parts != nil {
		t.Errorf("Groceries is %d%%: %s", shop.Percent, parts(shop))
	}
	if rent := find(t, p, "rent"); rent.Percent != 0 || rent.Parts != nil {
		t.Errorf("Rent is %d%%: %s", rent.Percent, parts(rent))
	}
	if pay := find(t, p, "pay"); pay.Percent != 100 || parts(pay) != "Bonus 100% 300000" {
		t.Errorf("Pay is %d%%: %s", pay.Percent, parts(pay))
	}
}

// Money back in one category makes the others more than the whole, and has no share itself.
func TestSharesWithMoneyBack(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Categories, spending("a", "A", ""), spending("a1", "A1", "a"), spending("a2", "A2", "a"),
		spending("b", "B", ""), spending("b1", "B1", "b"), spending("c", "C", ""), spending("d", "D", ""))
	receipt := row("receipt", today, "", -5000)
	receipt.Splits = []domain.CategorySplit{
		{CategoryID: "a1", Amount: money.New(-9000, "USD")}, {CategoryID: "a2", Amount: money.New(1000, "USD")},
		{CategoryID: "b", Amount: money.New(-100, "USD")}, {CategoryID: "b1", Amount: money.New(2600, "USD")}, {CategoryID: "c", Amount: money.New(500, "USD")},
	}
	kerneltest.Seed(t, f, kernel.Transactions, receipt)
	p := bySize(t, api)
	if got := tree(p.Spending.Categories); got != "A(A1 A2) C B(B1) D" {
		t.Errorf("got %s", got)
	}
	a, b := find(t, p, "a"), find(t, p, "b")
	if a.Percent != 0 || parts(a) != "A1 0% 9000, A2 0% -1000" {
		t.Errorf("A is %d%%: %s", a.Percent, parts(a))
	}
	if b.Percent != 0 || b.Total.Amount.Amount != 2500 || parts(b) != "B 0% -100, B1 0% 2600" {
		t.Errorf("B is %d%% of %v: %s", b.Percent, b.Total, parts(b))
	}
	// Without a rate for one amount nobody knows what the whole is.
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "yen", AccountID: "yen", Date: today, CategoryID: "d", Amount: money.New(-500, "JPY")})
	if a := find(t, bySize(t, api), "a"); a.Percent != 0 || parts(a) != "A1 0% 9000, A2 0% -1000" {
		t.Errorf("A is %d%%: %s", a.Percent, parts(a))
	}
}

// When a refund in one category makes another category exceed the side's net total,
// the category omits its percentage instead of reporting a false 100%.
func TestShareOmittedWhenCategoryExceedsNetSide(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Categories, spending("food", "Food", ""), spending("clothing", "Clothing", ""))
	receipt := row("receipt", today, "", -10000)
	receipt.Splits = []domain.CategorySplit{
		{CategoryID: "food", Amount: money.New(-12000, "USD")},
		{CategoryID: "clothing", Amount: money.New(2000, "USD")},
	}
	kerneltest.Seed(t, f, kernel.Transactions, receipt)
	p := bySize(t, api)
	if p.Spending.Total.Amount.Amount != 10000 {
		t.Fatalf("net spending = %d, want 10000", p.Spending.Total.Amount.Amount)
	}
	food, clothing := find(t, p, "food"), find(t, p, "clothing")
	if food.Total.Amount.Amount != 12000 || food.Percent != 0 {
		t.Errorf("Food = %d (%d%%), want 12000 (0%%)", food.Total.Amount.Amount, food.Percent)
	}
	if clothing.Activity != categories.CameBack || clothing.Percent != 0 {
		t.Errorf("Clothing = %v (%d%%), want cameBack (0%%)", clothing.Activity, clothing.Percent)
	}
}

func TestColorsAndTwins(t *testing.T) {
	f, api := empty(t)
	top, own := spending("top", "Top", ""), spending("own", "Same", "mid")
	top.Color, own.Color = "#111111", "#222222"
	kerneltest.Seed(t, f, kernel.Categories, top, spending("mid", "Mid", "top"), own, spending("under", "same ", "mid"), spending("bare", "Same", ""))
	p := bySize(t, api)
	for id, want := range map[string]string{"top": "#111111 false", "mid": "#111111 false", "own": "#222222 true", "under": "#111111 true", "bare": " false"} {
		if c := find(t, p, id); fmt.Sprint(c.Color, " ", c.Twin) != want {
			t.Errorf("%s: %q, %v", id, c.Color, c.Twin)
		}
	}
}
