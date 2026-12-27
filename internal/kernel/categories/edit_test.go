// SPDX-License-Identifier: MIT

package categories_test

import (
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
)

func TestDetails(t *testing.T) {
	_, api := household(t)
	meals := details(t, api, "meals")
	if meals.PartOf.Name != "Eating out" || !slices.Equal(meals.PartOf.Path, []string{"Food"}) || meals.Budgeted || meals.Uses != nil {
		t.Errorf("got %+v", meals)
	}
	if tax := meals.Tax; !tax.Deductible || tax.Line.Key != "24b" || tax.Line.Number == "" || tax.Sum.Amount.Amount != 5000 {
		t.Errorf("tax is %+v", tax) // since January 1, so without the lunch in December
	}
	if pay := details(t, api, "pay"); pay.Tax != nil || !pay.Budgeted || pay.PartOf != nil {
		t.Errorf("got %+v", pay)
	}
	if _, err := api.Category(t.Context(), "gone"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

func TestDetailsOfOneInABudgetedOne(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "b", Name: "Food", CategoryID: "food", Limit: money.New(1, "USD")})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "ship", Name: "Shipping", Kind: domain.KindExpense, Deductible: true})
	if d := details(t, api, "meals"); !d.Budgeted || d.Uses != nil {
		t.Errorf("got %+v", d)
	}
	if tax := details(t, api, "ship").Tax; tax.Line != (categories.TaxLine{}) || tax.Sum.Amount != money.New(0, "USD") {
		t.Errorf("got %+v", tax)
	}
}

func TestForm(t *testing.T) {
	f, api := household(t)
	form := must[categories.Form](t)(api.Form(t.Context(), "", ""))
	if form.Draft != (categories.Draft{Kind: categories.Spending}) || len(form.TaxLines) < 20 || !form.CanEdit {
		t.Errorf("got %+v", form)
	}
	if got := must[categories.Form](t)(api.Form(t.Context(), "", "pay")).Draft; got != (categories.Draft{Kind: categories.Income, PartOfID: "pay"}) {
		t.Errorf("got %+v", got)
	}
	want := categories.Draft{ID: "meals", Stamp: stamp(t, api, "meals"), Name: "Business meals", Kind: categories.Spending, PartOfID: "out", Deductible: true, TaxLine: "24b"}
	if got := draft(t, api, "meals"); got != want {
		t.Errorf("got %+v", got)
	}
	if _, err := api.Form(t.Context(), "gone", ""); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	f.Identity.Become(domain.RoleViewer)
	if must[categories.Form](t)(api.Form(t.Context(), "", "")).CanEdit || page(t, api, "").CanEdit || details(t, api, "food").CanEdit {
		t.Error("a viewer can edit")
	}
}

func TestChoices(t *testing.T) {
	_, api := household(t)
	for _, tt := range []struct {
		ask  categories.Ask
		want string
	}{
		{categories.Ask{For: categories.PartOf, Kind: categories.Spending}, "food out meals shop gifts rent"},
		{categories.Ask{For: categories.PartOf, Kind: categories.Spending, ID: "out"}, "food shop gifts rent"},
		{categories.Ask{For: categories.PartOf, Kind: categories.Income}, "pay bonus"},
		{categories.Ask{For: categories.From}, "food out meals shop gifts rent pay bonus"},
		{categories.Ask{For: categories.Into, ID: "food"}, "out meals shop gifts rent"},
		{categories.Ask{For: categories.Unused}, ""},
	} {
		var ids []string
		for _, c := range must[[]categories.Choice](t)(api.Choices(t.Context(), tt.ask)) {
			if c.ID == "meals" && !slices.Equal(c.Path, []string{"Food", "Eating out"}) || c.Stamp == "" {
				t.Errorf("got %+v", c)
			}
			ids = append(ids, c.ID)
		}
		if got := strings.Join(ids, " "); got != tt.want {
			t.Errorf("%+v: %s", tt.ask, got)
		}
	}
}

func TestAdd(t *testing.T) {
	f, api := household(t)
	add := categories.Draft{ID: "new", Name: " Paper ", Kind: categories.Spending, PartOfID: "food", Deductible: true, TaxLine: "18"}
	must[kernel.Receipt](t)(api.Add(t.Context(), add))
	want := domain.Category{ID: "new", Name: "Paper", Kind: domain.KindExpense, ParentID: "food", Deductible: true, TaxLine: "18"}
	if got := stored(t, f, "new"); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
	add.Name = "Other"
	if _, err := api.Add(t.Context(), add); !errors.Is(err, kernel.ErrExists) {
		t.Errorf("got %v", err)
	}
	// Income has no marks for taxes, and what is not deductible has no line.
	must[kernel.Receipt](t)(api.Add(t.Context(), categories.Draft{ID: "i", Name: "Tips", Kind: categories.Income, Deductible: true, TaxLine: "18"}))
	must[kernel.Receipt](t)(api.Add(t.Context(), categories.Draft{ID: "s", Name: "Toys", Kind: categories.Spending, TaxLine: "18"}))
	if a, b := stored(t, f, "i"), stored(t, f, "s"); a.Deductible || a.TaxLine != "" || b.TaxLine != "" {
		t.Errorf("got %+v and %+v", a, b)
	}
}

func TestDraftRefusals(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "b", Name: "Eating", CategoryID: "food", Limit: money.New(1, "USD")})
	before := f.Store.Dump()
	for _, tt := range []struct {
		draft categories.Draft
		want  string
	}{
		{categories.Draft{Name: "  ", Kind: categories.Spending}, "name name"},
		{categories.Draft{Name: "GROCERIES", Kind: categories.Spending, PartOfID: "food"}, "name nameTaken"},
		{categories.Draft{Name: "pay", Kind: categories.Spending}, "name nameTaken"},
		{categories.Draft{Name: "New", Kind: "other"}, "kind kind"},
		{categories.Draft{Name: "New", Kind: categories.Spending, PartOfID: "gone"}, "partOf part"},
		{categories.Draft{Name: "New", Kind: categories.Spending, Deductible: true, TaxLine: "none"}, "taxLine taxLine"},
		{categories.Draft{Kind: categories.Income, PartOfID: "food"}, "kind kind, name name"},
	} {
		tt.draft.ID = "new"
		if _, err := api.Add(t.Context(), tt.draft); problems(err) != tt.want {
			t.Errorf("want %s, got %v", tt.want, err)
		}
	}
	for _, tt := range []struct {
		change func(*categories.Draft)
		want   string
	}{
		{func(d *categories.Draft) { d.PartOfID = "out" }, "partOf part"},
		{func(d *categories.Draft) { d.PartOfID = "meals" }, "partOf part"},
		{func(d *categories.Draft) { d.PartOfID, d.Kind = "", categories.Income }, "kind kindBudget"},
		{func(d *categories.Draft) { d.Name = "groceries" }, "name nameTaken"},
	} {
		d := draft(t, api, "out")
		tt.change(&d)
		if _, err := api.Edit(t.Context(), d); problems(err) != tt.want {
			t.Errorf("want %s, got %v", tt.want, err)
		}
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a refusal changed something")
	}
}

func TestEdit(t *testing.T) {
	f, api := household(t)
	old := domain.Category{ID: "x", Name: "Twice", Kind: domain.KindExpense, Color: "#fff", CategoryClass: domain.ClassFixed, Deductible: true, TaxLine: "old", Custom: map[string]any{"k": "v"}}
	kerneltest.Seed(t, f, kernel.Categories, old, spending("y", "Twice", ""), spending("z", "Lost", "gone"))
	d := draft(t, api, "x")
	must[kernel.Receipt](t)(api.Edit(t.Context(), d)) // the name and an unknown line were there already
	if got := stored(t, f, "x"); !reflect.DeepEqual(got, old) {
		t.Errorf("got %+v", got)
	}
	d.Name, old.Name = "Once", "Once"
	must[kernel.Receipt](t)(api.Edit(t.Context(), d))
	if got := stored(t, f, "x"); !reflect.DeepEqual(got, old) {
		t.Errorf("got %+v", got)
	}
	if _, err := api.Edit(t.Context(), d); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("an old form got %v", err)
	}
	if d := draft(t, api, "z"); d.PartOfID != "" {
		t.Errorf("got %+v", d)
	}
	if _, err := api.Edit(t.Context(), categories.Draft{ID: "none", Name: "N", Kind: categories.Spending}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

func TestANewKindGoesAlong(t *testing.T) {
	f, api := household(t)
	// Turning a category with spending into income is refused so expenses never sit under an income category.
	d := draft(t, api, "out")
	d.Kind, d.PartOfID = categories.Income, ""
	effects := must[categories.EditEffects](t)(api.TryEdit(t.Context(), d))
	if !slices.Equal(effects.Along, []string{"Business meals"}) || effects.Tax.Adds != nil || effects.Tax.Drops.Amount.Amount != 5000 {
		t.Errorf("got %+v", effects)
	}
	if _, err := api.Edit(t.Context(), d); problems(err) != "kind kindExpenses" {
		t.Fatalf("expected kindExpenses refusal, got %v", err)
	}

	// Turning a category used only on a split line of an expense into income is also refused.
	kerneltest.Seed(t, f, kernel.Categories, spending("split-cat", "Split cat", ""))
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "tx-split-exp", AccountID: "bank", Date: today, Amount: money.New(-500, "USD"),
		Splits: []domain.CategorySplit{
			{CategoryID: "split-cat", Amount: money.New(-300, "USD")},
			{CategoryID: "shop", Amount: money.New(-200, "USD")},
		},
	})
	sd := draft(t, api, "split-cat")
	sd.Kind = categories.Income
	if _, err := api.Edit(t.Context(), sd); problems(err) != "kind kindExpenses" {
		t.Fatalf("expected kindExpenses refusal for split-used category, got %v", err)
	}

	// A spending category without outgoing payments (and its deductible child) can still become income.
	child := spending("perk-sub", "Perk sub", "perk")
	child.Deductible, child.TaxLine = true, "24b"
	kerneltest.Seed(t, f, kernel.Categories, spending("perk", "Perk", ""), child)
	pd := draft(t, api, "perk")
	pd.Kind = categories.Income
	must[kernel.Receipt](t)(api.Edit(t.Context(), pd))
	if c := stored(t, f, "perk-sub"); c.Kind != domain.KindIncome || c.Deductible || c.TaxLine != "" || c.ParentID != "perk" {
		t.Errorf("got %+v", c)
	}
}

func TestTryEdit(t *testing.T) {
	_, api := household(t)
	try := func(d categories.Draft) categories.EditEffects {
		return must[categories.EditEffects](t)(api.TryEdit(t.Context(), d))
	}
	d := draft(t, api, "shop")
	d.Deductible = true
	if got := try(d); got.Along != nil || got.Tax.Adds.Amount.Amount != 600 {
		t.Errorf("got %+v", got)
	}
	d = draft(t, api, "meals")
	d.Name, d.Deductible = "", false
	if got := try(d); got.Tax.Drops.Amount.Amount != 5000 {
		t.Errorf("got %+v", got)
	}
	d.Deductible = true
	for _, d := range []categories.Draft{d, {}, {ID: "new", Kind: categories.Spending, Deductible: true}, {ID: "shop"}} {
		if got := try(d); !reflect.DeepEqual(got, categories.EditEffects{}) {
			t.Errorf("%+v: %+v", d, got)
		}
	}
}

func TestRemove(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Categories,
		spending("a", "A", ""), spending("b", "B", "a"), spending("c", "C", "b"), spending("d", "D", "c"), spending("e", "E", "a"),
		income("odd", "Odd", "b"), spending("twin", "D", "a"))
	f.Store.Write(t, "settingskv", "cashflux:learn-tally", `{"shop":{"b":3}}`)
	kerneltest.Seed(t, f, kernel.Transactions, row("one", today, "e", -100))
	if _, err := api.Remove(t.Context(), "e", stamp(t, api, "e")); problems(err) != " used" {
		t.Errorf("got %v", err)
	}
	if _, err := api.RemoveUnused(t.Context(), []string{"c", "b"}); problems(err) != " nameTaken" {
		t.Errorf("got %v", err)
	}
	if p := page(t, api, ""); p.Unused != 3 {
		t.Errorf("%d are unused", p.Unused) // both D and Odd
	}
	removed := must[categories.Removed](t)(api.Remove(t.Context(), "b", stamp(t, api, "b")))
	if !slices.Equal(removed.MovedUp, []string{"C"}) {
		t.Errorf("got %+v", removed)
	}
	p := page(t, api, "")
	if got := tree(p.Spending.Categories) + "/" + tree(p.Income.Categories); got != "A(C(D) D E)/Odd" || len(naming(f, "b")) > 0 {
		t.Errorf("got %s, and %v name it", got, naming(f, "b"))
	}
	if _, err := api.Remove(t.Context(), "b", ""); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	must[kernel.Receipt](t)(api.RemoveUnused(t.Context(), []string{"twin", "gone", "twin", "c"}))
	if got := tree(page(t, api, "").Spending.Categories); got != "A(D E)" {
		t.Errorf("got %s", got)
	}
}

func TestRemoveRefusesTwoOfOneNameThatMeet(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Categories, spending("a", "A", ""), spending("b", "B", ""), spending("a1", "Same", "a"), spending("b1", "same", "b"))
	before := f.Store.Dump()
	if _, err := api.RemoveUnused(t.Context(), []string{"a", "b"}); problems(err) != " nameTaken" || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("got %v", err)
	}
}

func commands(t *testing.T, api categories.API) map[string]func() (kernel.Receipt, error) {
	t.Helper()
	ctx := t.Context()
	d, m, s := draft(t, api, "food"), merge(t, api, "food", categories.MergeTarget{ID: "rent"}), stamp(t, api, "spare")
	d.Name = "Meals"
	return map[string]func() (kernel.Receipt, error){
		"add": func() (kernel.Receipt, error) {
			return api.Add(ctx, categories.Draft{ID: "new", Name: "New", Kind: categories.Spending})
		},
		"edit": func() (kernel.Receipt, error) { return api.Edit(ctx, d) },
		"merge": func() (kernel.Receipt, error) {
			out, err := api.Merge(ctx, m)
			return out.Receipt, err
		},
		"remove": func() (kernel.Receipt, error) {
			out, err := api.Remove(ctx, "spare", s)
			return out.Receipt, err
		},
		"removeUnused": func() (kernel.Receipt, error) { return api.RemoveUnused(ctx, []string{"spare"}) },
	}
}

func TestEveryCommand(t *testing.T) {
	ready := func(t *testing.T) (*kerneltest.Fixture, categories.API) {
		t.Helper()
		f, api := household(t)
		kerneltest.Seed(t, f, kernel.Categories, spending("spare", "Spare", ""))
		return f, api
	}
	_, api := ready(t)
	for name := range commands(t, api) {
		t.Run(name, func(t *testing.T) {
			f, api := ready(t)
			run := commands(t, api)[name]
			before := f.Store.Dump()
			f.Identity.Become(domain.RoleViewer)
			if _, err := run(); !errors.Is(err, kernel.ErrForbidden) {
				t.Errorf("a viewer got %v", err)
			}
			f.Identity.Become(domain.RoleOwner)
			f.Store.FailCommits(errors.New("disk full"))
			if _, err := run(); err == nil || !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Errorf("a failed commit left something behind, or was hidden: %v", err)
			}
			f.Store.FailCommits(nil)
			receipt, err := run()
			if err != nil {
				t.Fatal(err)
			}
			after := f.Store.Dump()
			_, err = run()
			if err != nil && !errors.Is(err, kernel.ErrNotFound) && !errors.Is(err, kernel.ErrConflict) || !reflect.DeepEqual(after, f.Store.Dump()) {
				t.Errorf("a second submit got %v or changed something", err)
			}
			must[kernel.Receipt](t)(f.Undo(t.Context(), receipt))
			if !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Error("undo did not bring everything back")
			}
		})
	}
}

func TestDamagedRecordsAreReported(t *testing.T) {
	for _, place := range []struct {
		table, name string
		onPage      bool
	}{
		{"categories", "", true}, {"transactions", "", true}, {"budgets", "", true}, {"goals", "", true}, {"custompages", "", true}, {"documents", "", false},
		{"settingskv", "cashflux:prefs", true}, {"appkv", "cashflux:txntemplates", true}, {"settingskv", "cashflux:saved-txn-views", true},
		{"settingskv", "cashflux:learn-tally", false}, {"appkv", "cashflux:tx-filter", false},
	} {
		t.Run(place.table+place.name, func(t *testing.T) {
			f, api := household(t)
			ask := merge(t, api, "shop", categories.MergeTarget{ID: "out"})
			if place.name == "" {
				f.Store.Write(t, place.table, "broken", 7)
			} else {
				f.Store.Write(t, place.table, place.name, "{damaged")
			}
			f.Unreadable("a record is damaged on purpose")
			before := f.Store.Dump()
			if _, err := api.Merge(t.Context(), ask); err == nil || !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Errorf("a merge got %v", err)
			}
			if _, err := api.Page(t.Context(), categories.View{}); (err != nil) != place.onPage {
				t.Errorf("the page got %v", err)
			}
		})
	}
}

// A kind can only change when nothing relies on it: a bill or a goal that spends from the category, money
// back in it, or budgets that take it for income.
func TestAKindThatIsReliedOnStays(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Categories, spending("rent", "Rent", ""), spending("trip", "Trip", ""), spending("back", "Back", ""), spending("shared", "Shared", ""),
		domain.Category{ID: "job", Name: "Job", Kind: domain.KindIncome}, domain.Category{ID: "tips", Name: "Tips", Kind: domain.KindIncome}, domain.Category{ID: "side", Name: "Side", Kind: domain.KindIncome})
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "r", Label: "Flat", Amount: money.New(-100_00, "USD"), Cadence: domain.CadenceMonthly, CategoryID: "rent"},
		domain.Recurring{ID: "s", Label: "From Bo", Amount: money.New(50_00, "USD"), Cadence: domain.CadenceMonthly, CategoryID: "shared"})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "g", Name: "Japan", IsSinkingFund: true, CategoryID: "trip", TargetAmount: money.New(100_00, "USD")})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "b", AccountID: "bank", Date: today, Amount: money.New(5_00, "USD"), CategoryID: "back", MoneyBack: true})
	f.Store.Write(t, "settingskv", "cashflux:prefs", `{"budgetIncomeCategoryIds":["job"]}`)
	f.Store.Write(t, "settingskv", "cashflux:taxes", `{"2025":{"incomeCategoryIds":["side"],"sent":[null,null,null,null]}}`)
	for _, c := range []struct {
		id   string
		to   categories.Kind
		want string
	}{
		{"rent", categories.Income, "kind kindUsed"}, {"trip", categories.Income, "kind kindUsed"}, {"back", categories.Income, "kind kindExpenses"},
		{"job", categories.Spending, "kind kindIncome"}, {"side", categories.Spending, "kind kindIncome"}, {"shared", categories.Income, ""}, {"tips", categories.Spending, ""},
	} {
		d := draft(t, api, c.id)
		d.Kind = c.to
		_, err := api.Edit(t.Context(), d)
		if c.want == "" && err != nil || c.want != "" && problems(err) != c.want {
			t.Errorf("%s: %v, want %q", c.id, err, c.want)
		}
	}
}
