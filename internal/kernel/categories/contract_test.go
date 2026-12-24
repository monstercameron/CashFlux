// SPDX-License-Identifier: MIT

package categories_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestEmptyHouseholdQueries(t *testing.T) {
	f := kerneltest.New(t)
	api := categories.New(f.Kernel)
	ctx := t.Context()

	p := page(t, api, "")
	if p.Standing != (categories.Standing{Case: categories.NoCategories}) || !p.CanEdit ||
		p.Count != 0 || p.Matching != 0 || p.Unused != 0 ||
		len(p.Spending.Categories) != 0 || len(p.Income.Categories) != 0 ||
		p.Spending.Without != nil || p.Spending.Elsewhere != nil ||
		p.Income.Without != nil || p.Income.Elsewhere != nil ||
		len(p.Twins) != 0 || p.Uneven.Count != 0 {
		t.Errorf("empty page: %+v", p)
	}
	if _, err := api.Category(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Category on empty: got %v, want ErrNotFound", err)
	}
	form := must[categories.Form](t)(api.Form(ctx, "", ""))
	if form.Draft != (categories.Draft{Kind: categories.Spending}) || !form.CanEdit || len(form.TaxLines) == 0 {
		t.Errorf("empty form: %+v", form)
	}
	if got := must[categories.Form](t)(api.Form(ctx, "", "missing")).Draft; got != (categories.Draft{Kind: categories.Spending}) {
		t.Errorf("empty form with missing parent: %+v", got)
	}
	if _, err := api.Form(ctx, "missing", ""); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Form edit on empty: got %v, want ErrNotFound", err)
	}
	for _, ask := range []categories.Ask{
		{For: categories.PartOf, Kind: categories.Spending},
		{For: categories.PartOf, Kind: categories.Income},
		{For: categories.From},
		{For: categories.Into, ID: "missing"},
		{For: categories.Unused},
	} {
		if got := must[[]categories.Choice](t)(api.Choices(ctx, ask)); len(got) != 0 {
			t.Errorf("Choices(%+v) on empty: %+v", ask, got)
		}
	}
	if eff := must[categories.EditEffects](t)(api.TryEdit(ctx, categories.Draft{ID: "missing", Name: "Food", Kind: categories.Spending})); !reflect.DeepEqual(eff, categories.EditEffects{}) {
		t.Errorf("TryEdit on empty: %+v", eff)
	}
	if eff := must[categories.Effects](t)(api.TryMerge(ctx, categories.Merge{FromID: "missing", Into: categories.MergeTarget{NewName: "Food"}})); !reflect.DeepEqual(eff, categories.Effects{}) {
		t.Errorf("TryMerge on empty: %+v", eff)
	}
}

func TestEmptyHouseholdCommands(t *testing.T) {
	f := kerneltest.New(t)
	api := categories.New(f.Kernel)
	ctx := t.Context()
	before := f.Store.Dump()

	for name, err := range map[string]error{
		"edit": func() error {
			_, err := api.Edit(ctx, categories.Draft{ID: "missing", Name: "Food", Kind: categories.Spending})
			return err
		}(),
		"merge": func() error {
			_, err := api.Merge(ctx, categories.Merge{FromID: "missing", Into: categories.MergeTarget{NewName: "Food"}, NewID: "fresh"})
			return err
		}(),
		"remove": func() error {
			_, err := api.Remove(ctx, "missing", "")
			return err
		}(),
	} {
		if !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s on empty: got %v, want ErrNotFound", name, err)
		}
	}
	if rec := must[kernel.Receipt](t)(api.RemoveUnused(ctx, []string{"missing"})); rec.Changed() {
		t.Errorf("RemoveUnused on empty changed something: %+v", rec)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("empty-household refusals/no-op changed the store")
	}

	rec := must[kernel.Receipt](t)(api.Add(ctx, categories.Draft{ID: "c1", Name: "Food", Kind: categories.Spending}))
	if !rec.Changed() {
		t.Fatal("Add on empty did not change anything")
	}
	if got := stored(t, f, "c1"); got.Name != "Food" || got.Kind != domain.KindExpense {
		t.Errorf("added on empty: %+v", got)
	}
	must[kernel.Receipt](t)(f.Undo(ctx, rec))
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("Add undo on empty did not restore empty household")
	}
}

func TestViewerQueries(t *testing.T) {
	f, api := household(t)
	f.Identity.Become(domain.RoleViewer)
	ctx := t.Context()

	p := page(t, api, "")
	if p.CanEdit || p.Count != 8 || p.Standing.Case != categories.SomeWithout {
		t.Errorf("viewer Page: %+v", p)
	}
	d := details(t, api, "meals")
	if d.CanEdit || d.ID != "meals" || d.PartOf == nil || d.PartOf.ID != "out" {
		t.Errorf("viewer Category: %+v", d)
	}
	form := must[categories.Form](t)(api.Form(ctx, "meals", ""))
	if form.CanEdit || form.Draft.ID != "meals" {
		t.Errorf("viewer Form: %+v", form)
	}
	if choices := must[[]categories.Choice](t)(api.Choices(ctx, categories.Ask{For: categories.From})); len(choices) != 8 {
		t.Errorf("viewer Choices: got %d, want 8", len(choices))
	}
	ed := form.Draft
	ed.ID, ed.Kind, ed.PartOfID = "out", categories.Income, ""
	if eff := must[categories.EditEffects](t)(api.TryEdit(ctx, ed)); !slices.Equal(eff.Along, []string{"Business meals"}) {
		t.Errorf("viewer TryEdit: %+v", eff)
	}
	if eff := must[categories.Effects](t)(api.TryMerge(ctx, merge(t, api, "shop", categories.MergeTarget{ID: "out"}))); eff.From != "Groceries" || eff.Into != "Eating out" {
		t.Errorf("viewer TryMerge: %+v", eff)
	}
}

func TestRemovalNeverUncategorizesPayments(t *testing.T) {
	f, api := empty(t)
	ctx := t.Context()
	kerneltest.Seed(t, f, kernel.Categories,
		spending("food", "Food", ""),
		spending("future", "Future", ""),
		spending("part", "Part", ""),
		spending("target", "Target", ""),
	)
	split := row("s1", today, "", -1000)
	split.Splits = []domain.CategorySplit{
		{CategoryID: "part", Amount: money.New(-600, "USD")},
		{CategoryID: "target", Amount: money.New(-400, "USD")},
	}
	kerneltest.Seed(t, f, kernel.Transactions,
		row("t1", today, "food", -500),
		row("t2", day(2026, time.April, 5), "future", -200),
		split,
	)

	before := f.Store.Dump()
	for _, id := range []string{"food", "future", "part"} {
		if _, err := api.Remove(ctx, id, stamp(t, api, id)); problems(err) != " used" {
			t.Errorf("Remove(%q): got %v, want ProblemUsed", id, err)
		}
		if _, err := api.RemoveUnused(ctx, []string{id}); problems(err) != " used" {
			t.Errorf("RemoveUnused(%q): got %v, want ProblemUsed", id, err)
		}
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("refused category removals changed the store")
	}

	do(t, api, merge(t, api, "food", categories.MergeTarget{ID: "target"}))
	do(t, api, merge(t, api, "part", categories.MergeTarget{NewName: "Combined"}))
	for _, txn := range kerneltest.All(t, f, kernel.Transactions) {
		if txn.HasSplits() {
			for _, line := range txn.Splits {
				if line.CategoryID == "" {
					t.Errorf("split line in %s lost its category", txn.ID)
				}
			}
		} else if txn.CategoryID == "" {
			t.Errorf("payment %s lost its category", txn.ID)
		}
	}
}
