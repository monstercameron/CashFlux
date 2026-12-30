// SPDX-License-Identifier: MIT

package categories_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// today is the household's day: kerneltest.Now is late in the evening west of UTC.
var today = day(2026, time.March, 18)

func day(year int, month time.Month, d int) time.Time {
	return time.Date(year, month, d, 0, 0, 0, 0, time.UTC)
}

func row(id string, on time.Time, category string, cents int64) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "bank", Date: on, Payee: id, CategoryID: category, Amount: money.New(cents, "USD")}
}

func spending(id, name, in string) domain.Category {
	return domain.Category{ID: id, Name: name, Kind: domain.KindExpense, ParentID: in}
}

func income(id, name, in string) domain.Category {
	return domain.Category{ID: id, Name: name, Kind: domain.KindIncome, ParentID: in}
}

// empty is a household with an account and no categories.
func empty(t *testing.T) (*kerneltest.Fixture, categories.API) {
	t.Helper()
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "bank", Name: "Checking", Currency: "USD"}, domain.Account{ID: "second", Name: "Second", Currency: "USD"},
		domain.Account{ID: "yen", Name: "Yen", Currency: "JPY"})
	return f, categories.New(f.Kernel)
}

// household has Food with two categories in it, one of them with one more, and money both ways.
func household(t *testing.T) (*kerneltest.Fixture, categories.API) {
	t.Helper()
	f, api := empty(t)
	meals := spending("meals", "Business meals", "out")
	meals.Deductible, meals.TaxLine = true, "24b"
	kerneltest.Seed(t, f, kernel.Categories,
		spending("food", "Food", ""), spending("shop", "Groceries", "food"), spending("out", "Eating out", "food"), meals,
		spending("rent", "Rent", ""), spending("gifts", "Gifts", ""), income("pay", "Pay", ""), income("bonus", "Bonus", "pay"))
	split := row("split", day(2026, time.January, 9), "", -1000)
	split.Splits = []domain.CategorySplit{
		{CategoryID: "shop", Amount: money.New(-600, "USD")}, {CategoryID: "out", Amount: money.New(-300, "USD")},
		{CategoryID: "", Amount: money.New(-100, "USD")},
	}
	kerneltest.Seed(t, f, kernel.Transactions,
		row("too-old", day(2025, time.March, 31), "rent", -90000),
		row("oldest", day(2025, time.April, 1), "shop", -2000),
		split,
		row("lunch", day(2026, time.February, 1), "meals", -5000),
		row("older-lunch", day(2025, time.December, 31), "meals", -700),
		row("self", today, "food", -40),
		row("back", today, "gifts", 0),
		row("tomorrow", day(2026, time.March, 19), "shop", -99999),
		row("wages", day(2026, time.March, 1), "bonus", 300000),
		row("wrong", day(2026, time.March, 2), "rent", 1500),
		domain.Transaction{ID: "from", AccountID: "bank", Date: today, CategoryID: "", Amount: money.New(-7, "USD"), TransferAccountID: "second"},
		domain.Transaction{ID: "to", AccountID: "second", Date: today, CategoryID: "", Amount: money.New(7, "USD"), TransferAccountID: "bank"})
	return f, api
}

// must returns a function that unwraps a result and fails the test on an error.
func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func page(t *testing.T, api categories.API, search string) categories.Page {
	t.Helper()
	return must[categories.Page](t)(api.Page(t.Context(), categories.View{Search: search, By: categories.ByName}))
}

func details(t *testing.T, api categories.API, id string) categories.Details {
	t.Helper()
	return must[categories.Details](t)(api.Category(t.Context(), id))
}

func stamp(t *testing.T, api categories.API, id string) kernel.Stamp {
	return details(t, api, id).Stamp
}

func draft(t *testing.T, api categories.API, id string) categories.Draft {
	t.Helper()
	return must[categories.Form](t)(api.Form(t.Context(), id, "")).Draft
}

// tree writes a list of categories as names with what is in them in brackets.
func tree(list []categories.Category) string {
	var out []string
	for _, c := range list {
		text := c.Name
		if len(c.In) > 0 {
			text += "(" + tree(c.In) + ")"
		}
		out = append(out, text)
	}
	return strings.Join(out, " ")
}

func find(t *testing.T, p categories.Page, id string) categories.Category {
	t.Helper()
	var search func([]categories.Category) *categories.Category
	search = func(list []categories.Category) *categories.Category {
		for _, c := range list {
			if c.ID == id {
				return &c
			}
			if found := search(c.In); found != nil {
				return found
			}
		}
		return nil
	}
	found := search(slices.Concat(p.Spending.Categories, p.Income.Categories))
	if found == nil {
		t.Fatalf("%s is not on the page", id)
	}
	return *found
}

// problems returns the codes of an error with their fields.
func problems(err error) string {
	var invalid *kernel.InvalidError
	var out []string
	if errors.As(err, &invalid) {
		for _, p := range invalid.Problems {
			out = append(out, p.Field+" "+strings.TrimPrefix(p.Code, "categories.problem."))
		}
	}
	return strings.Join(out, ", ")
}

func stored(t *testing.T, f *kerneltest.Fixture, id string) domain.Category {
	t.Helper()
	for _, c := range kerneltest.All(t, f, kernel.Categories) {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("there is no category %q", id)
	return domain.Category{}
}

func TestPage(t *testing.T) {
	_, api := household(t)
	p := page(t, api, "")
	if got := tree(p.Spending.Categories); got != "Food(Eating out(Business meals) Groceries) Gifts Rent" {
		t.Errorf("spending is %s", got)
	}
	if got := tree(p.Income.Categories); got != "Pay(Bonus)" {
		t.Errorf("income is %s", got)
	}
	if !p.Since.Equal(day(2025, time.April, 1)) || !p.Today.Equal(today) || !p.CanEdit || p.Count != 8 || p.Matching != 8 {
		t.Errorf("got %+v", p)
	}
	if want := (categories.Standing{Case: categories.SomeWithout, Without: 1, Categories: 8}); p.Standing != want {
		t.Errorf("standing is %+v", p.Standing)
	}
	// 20.00 + 10.00 + 50.00 + 7.00 + 0.40; tomorrow, the transfer and what is older are not in it.
	if p.Spending.Total.Amount.Amount != 8740 || p.Spending.Without.Total.Amount.Amount != 100 || p.Spending.Without.Count != 1 || p.Spending.Elsewhere != nil {
		t.Errorf("spending is %+v", p.Spending)
	}
	if p.Income.Total.Amount.Amount != 301500 || p.Income.Without != nil || p.Income.Elsewhere.Total.Amount.Amount != 1500 {
		t.Errorf("income is %+v", p.Income)
	}
	food, out := find(t, p, "food"), find(t, p, "out")
	if food.Total.Amount.Amount != 8640 || food.Own.Amount.Amount != 40 || food.Count != 5 || !food.LastUsed.Equal(today) || !slices.Equal(food.InNames, []string{"Eating out", "Groceries"}) {
		t.Errorf("Food is %+v", food) // the split is one transaction, with two lines in Food
	}
	if out.Total.Amount.Amount != 6000 || out.Own.Amount.Amount != 300 || out.Count != 3 || find(t, p, "shop").Own != nil {
		t.Errorf("Eating out is %+v", out)
	}
	rent, pay := find(t, p, "rent"), find(t, p, "pay")
	if rent.Activity != categories.Active || rent.Total.Amount.Amount != 0 || !rent.LastUsed.Equal(day(2026, time.March, 2)) || !rent.Used {
		t.Errorf("Rent is %+v", rent)
	}
	if pay.Activity != categories.Active || pay.Used || pay.Own != nil || pay.Kind != categories.Income {
		t.Errorf("Pay is %+v", pay)
	}
	if meals := find(t, p, "meals"); !meals.Deductible || !meals.Used {
		t.Errorf("Business meals is %+v", meals)
	}
}

// What the page says of the rows adds up to what it says of all, at every level.
func TestTotalsAddUp(t *testing.T) {
	_, api := household(t)
	p := page(t, api, "")
	var check func(categories.Category)
	check = func(c categories.Category) {
		var sum int64
		for _, in := range c.In {
			sum += in.Total.Amount.Amount
			check(in)
		}
		if c.Own != nil {
			sum += c.Own.Amount.Amount
		}
		if (c.Own != nil || sum != 0) && sum != c.Total.Amount.Amount {
			t.Errorf("%s says %d and its parts %d", c.Name, c.Total.Amount.Amount, sum)
		}
	}
	for _, side := range []categories.Side{p.Spending, p.Income} {
		var sum int64
		for _, c := range side.Categories {
			check(c)
			sum += c.Total.Amount.Amount
		}
		for _, rest := range []*categories.Rest{side.Without, side.Elsewhere} {
			if rest != nil {
				sum += rest.Total.Amount.Amount
			}
		}
		if sum != side.Total.Amount.Amount {
			t.Errorf("the rows make %d of %d", sum, side.Total.Amount.Amount)
		}
	}
}

func TestStandingCases(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Transactions, row("a", today, "", -100))
	if got := page(t, api, "").Standing; got.Case != categories.NoCategories || got.Without != 1 {
		t.Errorf("without categories: %+v", got)
	}
	f, api = empty(t)
	kerneltest.Seed(t, f, kernel.Categories, spending("food", "Food", ""))
	kerneltest.Seed(t, f, kernel.Transactions, row(domain.AdjustmentPrefix+"1", today, "", -100))
	if got := page(t, api, "").Standing; got.Case != categories.Waiting || got.Without != 0 {
		t.Errorf("with only a balance correction: %+v", got)
	}
	f, api = empty(t)
	kerneltest.Seed(t, f, kernel.Categories, spending("food", "Food", ""))
	kerneltest.Seed(t, f, kernel.Transactions, row("old", day(2025, time.March, 31), "", -100))
	if got := page(t, api, "").Standing; got.Case != categories.Waiting {
		t.Errorf("without transactions: %+v", got)
	}
	if food := find(t, page(t, api, ""), "food"); food.Activity != categories.Untouched {
		t.Errorf("Food is %+v", food)
	}
	kerneltest.Seed(t, f, kernel.Transactions, row("last", day(2025, time.March, 31), "food", -100))
	if food := find(t, page(t, api, ""), "food"); food.Activity != categories.Dormant || !food.LastUsed.Equal(day(2025, time.March, 31)) {
		t.Errorf("Food is %+v", food)
	}
	kerneltest.Seed(t, f, kernel.Transactions, row("a", today, "food", -100))
	if got := page(t, api, "").Standing; got.Case != categories.AllFiled {
		t.Errorf("with all filed: %+v", got)
	}
	kerneltest.Seed(t, f, kernel.Transactions, row("b", today, "gone", -100))
	p := page(t, api, "")
	if p.Standing.Case != categories.SomeWithout || p.Standing.Without != 1 || p.Spending.Without.Total.Amount.Amount != 100 {
		t.Errorf("with one in a category that is gone: %+v", p)
	}
}

func TestActivities(t *testing.T) {
	f, api := empty(t)
	// A saw was handed back at the till, and paint bought for more.
	returned := row("returned", today, "", -4000)
	returned.Splits = []domain.CategorySplit{{CategoryID: "saws", Amount: money.New(3000, "USD")}, {CategoryID: "even", Amount: money.New(-7000, "USD")}}
	kerneltest.Seed(t, f, kernel.Categories,
		spending("tools", "Tools", ""), spending("saws", "Saws", "tools"), spending("new", "New", ""), spending("even", "Even", ""),
		spending("trip", "Trip", ""), spending("ahead", "Ahead", ""), spending("gone", "All back", ""))
	kerneltest.Seed(t, f, kernel.Transactions,
		row("bought", day(2025, time.March, 1), "saws", -5000), returned, row("glue", today, "tools", -1000),
		row("e1", today, "gone", -100), row("e2", today, "gone", 100), row("later", day(2026, time.April, 1), "ahead", -100),
		domain.Transaction{ID: "yen", AccountID: "yen", Date: today, CategoryID: "trip", Amount: money.New(-500, "JPY")})
	kerneltest.Seed(t, f, kernel.TxnLinks, // the whole purchase came back
		domain.TxnLink{ID: "l2", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"e1", "e2"}})
	p := page(t, api, "")
	tools := find(t, p, "tools")
	if tools.Activity != categories.CameBack || tools.Total.Amount.Amount != 2000 || tools.Own.Amount.Amount != -1000 {
		t.Errorf("Tools is %+v", tools)
	}
	if even := find(t, p, "even"); even.Activity != categories.Active || even.Total.Amount.Amount != 7000 || even.Count != 1 {
		t.Errorf("Even is %+v", even)
	}
	if back := find(t, p, "gone"); back.Activity != categories.Active || back.Total.Amount.Amount != 0 || back.Count != 0 || !back.AllBack {
		t.Errorf("All back is %+v", back)
	}
	if fresh := find(t, p, "new"); fresh.Activity != categories.Untouched || fresh.Used || !fresh.LastUsed.IsZero() {
		t.Errorf("New is %+v", fresh)
	}
	if ahead := find(t, p, "ahead"); ahead.Activity != categories.Untouched || !ahead.Used {
		t.Errorf("Ahead is %+v", ahead)
	}
	trip := find(t, p, "trip")
	if trip.Activity != categories.Active || trip.Count != 1 || !slices.Equal(trip.Total.Missing, []string{"JPY"}) || !slices.Equal(p.Missing, []string{"JPY"}) {
		t.Errorf("Trip is %+v, and the page leaves out %v", trip, p.Missing)
	}
}

func TestExcludedOnlyAndOppositeKindAreNotAllBack(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Categories, spending("work", "Work costs", ""), spending("dep", "Deposit only", ""))
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "hotel", AccountID: "chk", Date: today, CategoryID: "work", Amount: money.New(-200_00, "USD"), ExcludeFromReports: true},
		domain.Transaction{ID: "pos", AccountID: "chk", Date: today, CategoryID: "dep", Amount: money.New(25_00, "USD")},
	)
	work, err := api.Category(t.Context(), "work")
	if err != nil {
		t.Fatal(err)
	}
	if work.Activity != categories.Active || work.Count != 0 || work.AllBack {
		t.Fatalf("work = %+v, want Active, Count 0, AllBack false", work.Category)
	}
	dep, err := api.Category(t.Context(), "dep")
	if err != nil {
		t.Fatal(err)
	}
	if dep.Activity != categories.Active || dep.Count != 0 || dep.AllBack {
		t.Fatalf("dep = %+v, want Active, Count 0, AllBack false", dep.Category)
	}
}

func TestSearch(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Categories, spending("cafe", "Café", "out"))
	whole := page(t, api, "")
	for search, want := range map[string]string{
		" CAFE ": "Food(Eating out(Café))", "eating": "Food(Eating out(Business meals Café))", "food": "Food(Eating out(Business meals Café) Groceries)", "nothing": "",
	} {
		p := page(t, api, search)
		if got := tree(p.Spending.Categories); got != want {
			t.Errorf("%q shows %s", search, got)
		}
		if p.Count != 9 || p.Spending.Total.Amount != whole.Spending.Total.Amount || p.Spending.Without != nil || p.Standing != whole.Standing {
			t.Errorf("%q changes a figure: %+v", search, p)
		}
	}
	p := page(t, api, "cafe")
	if food := find(t, p, "food"); p.Matching != 1 || food.Total.Amount != find(t, whole, "food").Total.Amount || len(food.InNames) != 2 {
		t.Errorf("got %+v", p)
	}
}

// Categories in a circle, in one that is gone or in one of the other kind are on their own (#647).
func TestCirclesAreShown(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Categories,
		spending("a", "A", "b"), spending("b", "B", "a"), spending("c", "C", "a"), spending("self", "Self", "self"),
		spending("lost", "Lost", "gone"), income("odd", "Odd", "a"))
	kerneltest.Seed(t, f, kernel.Transactions, row("one", today, "a", -100), row("two", today, "b", -200), row("three", today, "c", -400))
	p := page(t, api, "")
	if got := tree(p.Spending.Categories) + "/" + tree(p.Income.Categories); got != "A(C) B Lost Self/Odd" {
		t.Errorf("got %s", got)
	}
	if find(t, p, "a").Total.Amount.Amount != 500 || p.Spending.Total.Amount.Amount != 700 {
		t.Errorf("got %+v", p.Spending)
	}
	// Merging one of a circle ends it.
	must[categories.Merged](t)(api.Merge(t.Context(), categories.Merge{FromID: "b", Stamp: stamp(t, api, "b"), Into: categories.MergeTarget{ID: "a"}}))
	if got := stored(t, f, "a").ParentID; got != "" {
		t.Errorf("A is still in %q", got)
	}
}

func TestTwins(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Categories,
		spending("t1", "Travel", ""), spending("t2", " travel ", ""), income("t3", "Travel", ""), spending("t4", "Travel", "t1"),
		spending("h1", "Hotels", "t1"), spending("h2", "Hotels", "t1"))
	kerneltest.Seed(t, f, kernel.Transactions, row("one", today, "t2", -100))
	want := []categories.Twin{{ID: "h2", IntoID: "h1", Name: "Hotels", Parent: "Travel"}, {ID: "t1", IntoID: "t2", Name: " travel "}}
	got := page(t, api, "").Twins
	slices.SortFunc(got, func(x, y categories.Twin) int { return strings.Compare(x.ID, y.ID) })
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}
