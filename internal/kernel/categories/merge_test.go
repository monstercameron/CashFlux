// SPDX-License-Identifier: MIT

package categories_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	engine "github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// everywhere is a household whose Groceries stands in every place that can name a category.
func everywhere(t *testing.T) (*kerneltest.Fixture, categories.API) {
	t.Helper()
	f, api := household(t)
	chart := &domain.WidgetSpec{ID: "w", Title: "Food chart", Pipeline: &domain.Pipeline{Source: domain.Source{Series: domain.SeriesSpec{Filter: "cat:Groceries"}}}}
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "b1", Name: "At home", CategoryID: "shop", Limit: money.New(1, "USD")},
		domain.Budget{ID: "b2", Name: "All meals", CategoryID: "out", CategoryIDs: []string{"out", "shop"}, Limit: money.New(1, "USD")},
		domain.Budget{ID: "b3", Name: "Restaurants", CategoryID: "out", Limit: money.New(1, "USD")})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "g", Name: "Big shop", CategoryID: "shop", TargetAmount: money.New(1, "USD"), CurrentAmount: money.New(0, "USD")})
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "r", Label: "Milk", CategoryID: "shop", Amount: money.New(-1, "USD"), Cadence: domain.CadenceMonthly, NextDue: today})
	kerneltest.Seed(t, f, kernel.Rules, engine.Rule{ID: "r1", Match: "a", SetCategoryID: "shop"}, engine.Rule{ID: "r2", Match: "b", SetCategoryID: "shop"})
	kerneltest.Seed(t, f, kernel.Workflows, workflow.Workflow{ID: "w", Name: "File it", Actions: []workflow.Action{{Kind: "setCategory", CategoryID: "shop"}}})
	kerneltest.Seed(t, f, kernel.Placements, domain.Placement{ID: "p", Spec: *chart})
	kerneltest.Seed(t, f, kernel.CustomPages, domain.CustomPage{ID: "c", Name: "Mine", Widgets: []domain.PageWidget{
		{ID: "w1", Binding: domain.WidgetBinding{Filter: "cat:shop"}}, {ID: "w2", Title: "Old", Spec: chart}, {ID: "w3", Spec: chart}, {ID: "w4"},
	}})
	kerneltest.Seed(t, f, kernel.Documents, domain.Document{ID: "d", Filename: "file.csv"})
	view, err := json.Marshal(map[string]string{"v": `{"id":"v","name":"Shops","criteria":{"category":"shop"}}`})
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []struct{ table, name, value string }{
		{"appkv", "cashflux:txntemplates", `{"items":[{"id":"f1","name":"Weekly","categoryId":"shop"},{"id":"f2","name":"None"}]}`},
		{"settingskv", "cashflux:saved-txn-views", string(view)},
		{"settingskv", "cashflux:prefs", `{"theme":"dark","budgetIncomeCategoryIds":["pay","shop"]}`},
		{"settingskv", "cashflux:taxes", `{"2025":{"incomeCategoryIds":["shop"],"sent":[null,null,null,null]}}`},
		{"appkv", "regularSpendOverrides.v1", `{"essentialCategoryIds":["shop","rent"]}`},
		{"settingskv", "cashflux:subs-detect-prefs", `{"excludedCategoryIds":["shop"]}`},
		{"settingskv", "cashflux:learn-tally", `{"market":{"shop":3,"out":1},"other":{"rent":1}}`},
		{"appkv", "cashflux:tx-filter", `{"category":"shop"}`},
		{"appkv", "cashflux:import-lines:d", `[{"categoryId":"shop"}]`},
		{"appkv", "cashflux:import-draft:d", `{"rows":[{"category":"shop"}]}`},
	} {
		f.Store.Write(t, v.table, v.name, v.value)
	}
	return f, api
}

// naming returns the records that have a word in them as a text, or in a text that is JSON itself. What the
// history leaves out keeps the id on purpose, and whoever reads it gets the other category.
func naming(f *kerneltest.Fixture, word string) []string {
	var out []string
	for table, records := range f.Store.Dump() {
		for id, raw := range records {
			if table == "appkv" && id == "cashflux:category-merges" || !kernel.InHistory(table, id) {
				continue
			}
			if strings.Contains(strings.ReplaceAll(raw, `\`, ""), `"`+word+`"`) || strings.Contains(raw, "cat:"+word) {
				out = append(out, table+"/"+id)
			}
		}
	}
	slices.Sort(out)
	return out
}

func merge(t *testing.T, api categories.API, from string, into categories.MergeTarget) categories.Merge {
	t.Helper()
	return categories.Merge{FromID: from, Stamp: stamp(t, api, from), Into: into, NewID: "fresh"}
}

func try(t *testing.T, api categories.API, ask categories.Merge) categories.Effects {
	t.Helper()
	return must[categories.Effects](t)(api.TryMerge(t.Context(), ask))
}

func do(t *testing.T, api categories.API, ask categories.Merge) categories.Merged {
	t.Helper()
	return must[categories.Merged](t)(api.Merge(t.Context(), ask))
}

func TestDetailsNameEveryUse(t *testing.T) {
	_, api := everywhere(t)
	d := details(t, api, "shop")
	var uses []string
	for _, use := range d.Uses {
		uses = append(uses, string(use.Kind)+":"+use.Name)
	}
	want := "budget:All meals budget:At home goal:Big shop bill:Milk rules: favorite:Weekly workflow:File it filter:Shops " +
		"tile:Food chart tile:Food chart tile:Mine tile:Old income: taxes: essentials: ignored:"
	if got := strings.Join(uses, " "); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if d.Uses[4].Count != 2 || !d.Budgeted || d.PartOf.Name != "Food" || *d.Tax != (categories.Tax{}) || !d.CanEdit {
		t.Errorf("got %+v", d)
	}
}

// Nothing in the data names a category that was merged: income for budgets, estimates for taxes and
// everything else name the one that took over (#646, #648).
func TestMergeLeavesNoTrace(t *testing.T) {
	f, api := everywhere(t)
	if got := naming(f, "shop"); len(got) < 18 {
		t.Fatalf("the household does not name it everywhere: %v", got)
	}
	before, total := f.Store.Dump(), page(t, api, "").Spending.Total
	ask := merge(t, api, "shop", categories.MergeTarget{ID: "out"})
	want := categories.Effects{
		From: "Groceries", Into: "Eating out", Transactions: 3, Rules: 2, Budgets: []string{"All meals", "At home"},
		Others: slices.DeleteFunc(details(t, api, "shop").Uses, func(u categories.Use) bool {
			return u.Kind == categories.UsedByBudget || u.Kind == categories.UsedByRules
		}),
		Double: []string{"At home", "Restaurants"},
		Earlier: []categories.EarlierBudget{
			{Name: "At home", Month: day(2026, 2, 1), Before: money.New(0, "USD"), After: money.New(5000, "USD")},
			{Name: "Restaurants", Month: day(2026, 1, 1), Before: money.New(300, "USD"), After: money.New(900, "USD")},
		},
	}
	if got := try(t, api, ask); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	merged := do(t, api, ask)
	if merged.ID != "out" || merged.Name != "Eating out" {
		t.Errorf("got %+v", merged)
	}
	if left := append(naming(f, "shop"), naming(f, "Groceries")...); len(left) > 0 {
		t.Errorf("these still name it: %v", left)
	}
	if after := page(t, api, "").Spending.Total; !reflect.DeepEqual(after, total) {
		t.Errorf("spending was %v and is %v", total, after)
	}
	for _, b := range kerneltest.All(t, f, kernel.Budgets) {
		if b.ID == "b2" && !slices.Equal(b.CategoryIDs, []string{"out"}) {
			t.Errorf("a budget names it twice: %v", b.CategoryIDs)
		}
	}
	if raw := f.Store.Dump()["settingskv"]["cashflux:learn-tally"]; !strings.Contains(raw, `\"out\":4`) {
		t.Errorf("what was learned is %s", raw)
	}
	must[kernel.Receipt](t)(f.Undo(t.Context(), merged.Receipt))
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("undo did not bring everything back")
	}
}

func TestMergeIntoANewOne(t *testing.T) {
	f, api := household(t)
	meals := stored(t, f, "meals")
	meals.Color, meals.CategoryClass, meals.Custom = "#123456", domain.ClassFixed, map[string]any{"a": "b"}
	kerneltest.Seed(t, f, kernel.Categories, meals, spending("snacks", "Snacks", "meals"))
	ask := merge(t, api, "meals", categories.MergeTarget{NewName: "  Client meals "})
	effects := try(t, api, ask)
	if effects.Into != "Client meals" || effects.Transactions != 2 || !reflect.DeepEqual(effects.Tax, categories.TaxShift{}) || !slices.Equal(effects.Children, []string{"Snacks"}) {
		t.Errorf("got %+v", effects)
	}
	if merged := do(t, api, ask); merged.ID != "fresh" {
		t.Errorf("got %+v", merged)
	}
	want := meals
	want.ID, want.Name = "fresh", "Client meals"
	if got := stored(t, f, "fresh"); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
	if got := tree(page(t, api, "").Spending.Categories); got != "Food(Eating out(Client meals(Snacks)) Groceries) Gifts Rent" {
		t.Errorf("got %s", got)
	}
}

func TestMergeMovesTheOnesInIt(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Categories, spending("rs", "GROCERIES", "rent"), income("odd", "Odd", "food"))
	ask := merge(t, api, "food", categories.MergeTarget{ID: "rent"})
	effects := try(t, api, ask)
	if !slices.Equal(effects.Children, []string{"Eating out", "Groceries"}) || !slices.Equal(effects.Twins, []string{"Groceries"}) || effects.TakesPlace || effects.Nothing {
		t.Errorf("got %+v", effects)
	}
	do(t, api, ask)
	p := page(t, api, "")
	if got := tree(p.Spending.Categories) + "/" + tree(p.Income.Categories); got != "Gifts Rent(Eating out(Business meals) GROCERIES Groceries)/Odd Pay(Bonus)" {
		t.Errorf("got %s", got)
	}
	if got := naming(f, "food"); len(got) > 0 {
		t.Errorf("left: %v", got)
	}
}

func TestMergeIntoOneInIt(t *testing.T) {
	_, api := household(t)
	ask := merge(t, api, "food", categories.MergeTarget{ID: "meals"})
	effects := try(t, api, ask)
	if !effects.TakesPlace || !slices.Equal(effects.Children, []string{"Eating out", "Groceries"}) || effects.Tax.Adds.Amount != 40 || effects.Tax.Drops != nil {
		t.Errorf("got %+v", effects)
	}
	do(t, api, ask)
	if got := tree(page(t, api, "").Spending.Categories); got != "Business meals(Eating out Groceries) Gifts Rent" {
		t.Errorf("got %s", got)
	}
}

// What a merge says about the deductible spending is the difference it then makes (#648).
func TestMergeSaysWhatItDoesToTaxes(t *testing.T) {
	for _, tt := range []struct {
		from, into  string
		adds, drops int64
	}{{"shop", "meals", 600, 0}, {"meals", "shop", 0, 5000}, {"shop", "out", 0, 0}, {"gifts", "meals", 0, 0}, {"rent", "meals", 0, 0}} {
		_, api := household(t)
		ask := merge(t, api, tt.from, categories.MergeTarget{ID: tt.into})
		shift := try(t, api, ask).Tax
		var adds, drops int64
		if shift.Adds != nil {
			adds = shift.Adds.Amount
		}
		if shift.Drops != nil {
			drops = shift.Drops.Amount
		}
		if adds != tt.adds || drops != tt.drops {
			t.Errorf("%s into %s: %d more and %d less", tt.from, tt.into, adds, drops)
		}
		do(t, api, ask)
		var deductible int64
		if tt.from != "meals" {
			deductible = details(t, api, "meals").Tax.Sum.Amount.Amount
		}
		if deductible != 5000+adds-drops {
			t.Errorf("%s into %s: %d is deductible then", tt.from, tt.into, deductible)
		}
	}
}

func TestMergeOfAnUnusedOne(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Categories, spending("a", "A", ""), spending("b", "B", ""))
	if got := try(t, api, merge(t, api, "a", categories.MergeTarget{ID: "b"})); !got.Nothing || got.From != "A" || got.Into != "B" {
		t.Errorf("got %+v", got)
	}
}

func TestMergeRefusesLongNewName(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Categories, spending("a", "A", ""))
	_, err := api.Merge(t.Context(), merge(t, api, "a", categories.MergeTarget{NewName: strings.Repeat("x", 121)}))
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || len(invalid.Problems) != 1 || invalid.Problems[0].Code != "categories.problem.nameTooLong" || invalid.Problems[0].Field != "into" {
		t.Fatalf("got %v, want categories.problem.nameTooLong on field into", err)
	}
	if _, err := api.Merge(t.Context(), merge(t, api, "a", categories.MergeTarget{NewName: strings.Repeat("x", 120)})); err != nil {
		t.Fatalf("120-char name refused: %v", err)
	}
}

// Budgets of two people for one category are no double count, and neither are two that met before.
func TestMergeDouble(t *testing.T) {
	f, api := household(t)
	of := func(id, name, owner, category string) domain.Budget {
		scope := domain.ScopeShared
		if owner != "" {
			scope = domain.ScopeIndividual
		}
		return domain.Budget{ID: id, Name: name, Scope: scope, OwnerID: owner, CategoryID: category, Limit: money.New(1, "USD")}
	}
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, f, kernel.Budgets, of("1", "Food", "", "food"), of("2", "Out", "", "out"), of("3", "Ana's gifts", "ana", "gifts"), of("4", "Ben's rent", "ben", "rent"))
	for _, tt := range []struct{ from, into, want string }{
		{"gifts", "rent", ""}, {"shop", "out", ""}, {"gifts", "shop", "Ana's gifts, Food"}, {"rent", "meals", "Ben's rent, Food, Out"},
	} {
		if got := strings.Join(try(t, api, merge(t, api, tt.from, categories.MergeTarget{ID: tt.into})).Double, ", "); got != tt.want {
			t.Errorf("%s into %s: %s", tt.from, tt.into, got)
		}
	}
}

func TestMergeRefusals(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Categories, spending("gifts2", "gifts", "food"))
	before := f.Store.Dump()
	for name, tt := range map[string]struct {
		from string
		into categories.MergeTarget
		want string
	}{
		"neither":             {"shop", categories.MergeTarget{}, "into into"},
		"both":                {"shop", categories.MergeTarget{ID: "rent", NewName: "New"}, "into into"},
		"itself":              {"shop", categories.MergeTarget{ID: "shop"}, "into into"},
		"gone":                {"shop", categories.MergeTarget{ID: "gone"}, "into into"},
		"the other kind":      {"shop", categories.MergeTarget{ID: "pay"}, "into into"},
		"no name":             {"shop", categories.MergeTarget{NewName: " "}, "into name"},
		"one of the name":     {"shop", categories.MergeTarget{NewName: " rent"}, "into intoName"},
		"several":             {"shop", categories.MergeTarget{NewName: "Gifts"}, "into intoSeveral"},
		"one of another kind": {"rent", categories.MergeTarget{NewName: "Pay"}, "into nameTaken"},
	} {
		ask := merge(t, api, tt.from, tt.into)
		if _, err := api.Merge(t.Context(), ask); problems(err) != tt.want {
			t.Errorf("%s: %v", name, err)
		}
		if got := try(t, api, ask); !reflect.DeepEqual(got, categories.Effects{}) {
			t.Errorf("%s: %+v", name, got)
		}
	}
	_, err := api.Merge(t.Context(), merge(t, api, "shop", categories.MergeTarget{NewName: "rent"}))
	var inUse *categories.NameInUseError
	if !errors.As(err, &inUse) || inUse.By.ID != "rent" || !errors.Is(err, kernel.ErrInvalid) || inUse.Error() == "" {
		t.Errorf("got %v", err)
	}
	gone := categories.Merge{FromID: "gone", Into: categories.MergeTarget{ID: "rent"}}
	if got := try(t, api, gone); !reflect.DeepEqual(got, categories.Effects{}) {
		t.Errorf("a category that is gone: %+v", got)
	}
	if _, err := api.Merge(t.Context(), gone); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a category that is gone: %v", err)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a refusal changed something")
	}
	do(t, api, merge(t, api, "shop", categories.MergeTarget{NewName: "groceries"})) // its own name is free
}

func TestMergeNamesLatestChangedMonth(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Categories, spending("shop", "Groceries", ""), spending("rent", "Rent", ""))
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
		ID: "b-rent", Name: "Rent budget", CategoryID: "rent",
		Period: domain.PeriodMonthly, Limit: money.New(100000, "USD"),
	})
	kerneltest.Seed(t, f, kernel.Transactions,
		row("t-oct", day(2025, 10, 5), "shop", -5000),
		row("t-nov", day(2025, 11, 5), "shop", -8000),
	)
	got := try(t, api, merge(t, api, "shop", categories.MergeTarget{ID: "rent"}))
	want := []categories.EarlierBudget{
		{Name: "Rent budget", Month: day(2025, 11, 1), Before: money.New(0, "USD"), After: money.New(8000, "USD")},
	}
	if !reflect.DeepEqual(got.Earlier, want) {
		t.Fatalf("Earlier = %+v, want %+v", got.Earlier, want)
	}
}

func TestMergeHandlesNullAndMalformedMergeMap(t *testing.T) {
	readMerges := func(t *testing.T, f *kerneltest.Fixture) string {
		t.Helper()
		return must[string](t)(kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (string, error) {
			v, _, err := kernel.Stored(r, kernel.Values, kernel.MergesKey)
			return v, err
		}))
	}

	t.Run("literal null does not panic and preserves undo redo", func(t *testing.T) {
		f, api := empty(t)
		kerneltest.Seed(t, f, kernel.Categories, spending("from", "From", ""), spending("into", "Into", ""))
		f.Store.Write(t, "appkv", kernel.MergesKey, "null")
		before := f.Store.Dump()

		merged := do(t, api, merge(t, api, "from", categories.MergeTarget{ID: "into"}))
		afterMerge := f.Store.Dump()
		if got := readMerges(t, f); got != `{"from":"into"}` {
			t.Fatalf("merges map = %q, want %q", got, `{"from":"into"}`)
		}

		undo := must[kernel.Receipt](t)(f.Undo(t.Context(), merged.Receipt))
		if !reflect.DeepEqual(f.Store.Dump(), before) {
			t.Fatal("undo did not restore store after merge over literal null")
		}
		must[kernel.Receipt](t)(f.Undo(t.Context(), undo))
		if !reflect.DeepEqual(f.Store.Dump(), afterMerge) {
			t.Fatal("redo did not restore merged store")
		}
	})

	t.Run("whitespace merge map initializes cleanly", func(t *testing.T) {
		f, api := empty(t)
		kerneltest.Seed(t, f, kernel.Categories, spending("from", "From", ""), spending("into", "Into", ""))
		f.Store.Write(t, "appkv", kernel.MergesKey, "   ")

		do(t, api, merge(t, api, "from", categories.MergeTarget{ID: "into"}))
		if got := readMerges(t, f); got != `{"from":"into"}` {
			t.Fatalf("merges map = %q, want %q", got, `{"from":"into"}`)
		}
	})

	for _, raw := range []string{"{broken", `["a","b"]`, "42"} {
		t.Run("malformed "+raw, func(t *testing.T) {
			f, api := empty(t)
			kerneltest.Seed(t, f, kernel.Categories, spending("from", "From", ""), spending("into", "Into", ""))
			f.Store.Write(t, "appkv", kernel.MergesKey, raw)
			before := f.Store.Dump()

			_, err := api.Merge(t.Context(), merge(t, api, "from", categories.MergeTarget{ID: "into"}))
			if err == nil {
				t.Fatalf("expected error for malformed merge map %q", raw)
			}
			if !strings.Contains(err.Error(), "categories: read category merges:") {
				t.Fatalf("unexpected error for malformed merge map %q: %v", raw, err)
			}
			if !reflect.DeepEqual(f.Store.Dump(), before) {
				t.Fatalf("malformed merge map %q left store modified", raw)
			}
		})
	}
}
