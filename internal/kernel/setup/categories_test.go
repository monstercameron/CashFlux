// SPDX-License-Identifier: MIT

package setup_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/money"
)

// categoriesOf returns the names of the categories of a household by id.
func categoriesOf(t *testing.T, f *kerneltest.Fixture) map[string]string {
	t.Helper()
	all, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]domain.Category, error) { return kernel.List(r, kernel.Categories) })
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, c := range all {
		out[c.ID] = c.Name
	}
	return out
}

func stepOf(page setup.Page, step setup.Step) setup.StepState {
	return page.Steps[slices.IndexFunc(page.Steps, func(s setup.StepState) bool { return s.Step == step })]
}

func TestAddCategories(t *testing.T) {
	f, area := open(t)
	offered := read(t, area).Starters
	if len(offered) != 12 {
		t.Fatalf("offered are %+v", offered)
	}
	receipt, err := area.AddCategories(t.Context(), offered)
	if err != nil || len(receipt.Changes) != len(offered) {
		t.Fatalf("%d changes, %v", len(receipt.Changes), err)
	}
	all, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]domain.Category, error) { return kernel.List(r, kernel.Categories) })
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range offered {
		kind := domain.KindExpense
		if s.Income {
			kind = domain.KindIncome
		}
		if !slices.ContainsFunc(all, func(c domain.Category) bool { return c.Name == s.Name && c.Kind == kind && c.ParentID == "" }) {
			t.Errorf("%+v is not among %+v", s, all)
		}
	}
	// Report R7-S8-2: essential starter categories carry Need without altering CategoryClass (Flex).
	byID := map[string]domain.Category{}
	for _, c := range all {
		byID[c.ID] = c
	}
	for _, id := range []string{"starter-housing", "starter-utilities", "starter-groceries", "starter-transport", "starter-insurance", "starter-health"} {
		if byID[id].Need != domain.NeedNeed {
			t.Errorf("starter %s Need = %q, want need", id, byID[id].Need)
		}
		if byID[id].CategoryClass != "" {
			t.Errorf("starter %s CategoryClass = %q, want empty so Flex is unchanged", id, byID[id].CategoryClass)
		}
	}
	if byID["starter-eating-out"].Need != domain.NeedUnset {
		t.Errorf("starter-eating-out Need = %q, want unset", byID["starter-eating-out"].Need)
	}
	page := read(t, area)
	if page.Starters != nil || stepOf(page, setup.Categories) != (setup.StepState{Step: setup.Categories, Done: true, Count: 12}) {
		t.Errorf("afterwards: %+v, %+v", page.Starters, page.Steps)
	}
	if receipt, err := area.AddCategories(t.Context(), offered); err != nil || receipt.Changed() {
		t.Errorf("twice: %+v, %v", receipt, err)
	}
	// One undo takes all of them back, and they are offered again.
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if left := categoriesOf(t, f); len(left) != 0 || len(read(t, area).Starters) != 12 {
		t.Errorf("after the undo there are %v", left)
	}
}

func TestAddCategoriesTakesWhatWasPicked(t *testing.T) {
	f, area := open(t)
	// What a page says about money that comes in does not count.
	if _, err := area.AddCategories(t.Context(), []setup.Starter{{Key: "groceries", Name: "  Food shop ", Income: true}, {Key: "travel", Name: "Travel"}}); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"starter-groceries": "Food shop", "starter-travel": "Travel"}
	if got := categoriesOf(t, f); !reflect.DeepEqual(got, want) {
		t.Errorf("there are %v", got)
	}
	if c, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Category, error) {
		c, _, err := kernel.Get(r, kernel.Categories, "starter-groceries")
		return c, err
	}); err != nil || c.Kind != domain.KindExpense {
		t.Errorf("%+v, %v", c, err)
	}
	// A second try, from another window for example, neither renames one nor brings back what was left out.
	receipt, err := area.AddCategories(t.Context(), []setup.Starter{{Key: "groceries", Name: "Groceries"}, {Key: "health", Name: "Health"}})
	if got := categoriesOf(t, f); err != nil || receipt.Changed() || !reflect.DeepEqual(got, want) {
		t.Errorf("then there are %v, %v", got, err)
	}
}

// Somebody can add a category while the step is open. What has the same name is not added again,
// wherever it is.
func TestAddCategoriesLeavesOutWhatIsThere(t *testing.T) {
	f, area := open(t)
	offered := read(t, area).Starters
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "mine", Name: "eating  OUT ", Kind: domain.KindExpense},
		domain.Category{ID: "within", Name: "Groceries", Kind: domain.KindExpense, ParentID: "mine"})
	if _, err := area.AddCategories(t.Context(), offered); err != nil {
		t.Fatal(err)
	}
	got := categoriesOf(t, f)
	if len(got) != 12 || got["mine"] != "eating  OUT " || got["starter-eating-out"] != "" || got["starter-groceries"] != "" {
		t.Errorf("there are %v", got)
	}
}

func TestAddCategoriesRefuses(t *testing.T) {
	f, area := open(t)
	for name, tt := range map[string]struct {
		picked      []setup.Starter
		field, code string
	}{
		"nothing":            {nil, "", setup.ProblemNoCategory},
		"one of its own":     {[]setup.Starter{{Key: "other", Name: "Other"}}, "", setup.ProblemStarter},
		"one of them twice":  {[]setup.Starter{{Key: "travel", Name: "Travel"}, {Key: "travel", Name: "Trips"}}, "", setup.ProblemStarter},
		"an empty name":      {[]setup.Starter{{Key: "salary", Name: "Salary"}, {Key: "travel", Name: " "}}, "travel", setup.ProblemCategoryName},
		"a name given twice": {[]setup.Starter{{Key: "housing", Name: "Home"}, {Key: "utilities", Name: "home "}}, "utilities", setup.ProblemCategoryTwice},
	} {
		_, err := area.AddCategories(t.Context(), tt.picked)
		problem(t, err, tt.field, tt.code)
		if got := categoriesOf(t, f); len(got) != 0 {
			t.Errorf("%s: there are %v", name, got)
		}
	}
}

// Nobody is asked in a household that is in use without categories: it was brought along, came from
// another device, or is kept that way. Nothing is added by itself, and the step can still be opened.
func TestNobodyIsAskedForCategoriesInAHouseholdInUse(t *testing.T) {
	for name, seed := range map[string]func(*testing.T, *kerneltest.Fixture){
		"a transaction": func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Transactions, purchase("coffee", "checking", day(0)))
		},
		"a budget": func(t *testing.T, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "b", Name: "Food", Period: domain.PeriodMonthly, Limit: money.New(100, "USD")})
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, area := open(t)
			kerneltest.Seed(t, f, kernel.Accounts, account("checking", "Checking", domain.TypeChecking))
			kerneltest.Seed(t, f, kernel.Recurring, item("rent", "Rent", -140000, 14), item("job", "Paycheck", 215000, 2))
			if page := read(t, area); page.Next != setup.Categories {
				t.Errorf("a household that is being set up is asked for %q", page.Next)
			}
			seed(t, f)
			page := read(t, area)
			if page.Next != setup.People || !stepOf(page, setup.Categories).Skipped || len(page.Starters) != 12 {
				t.Errorf("next is %q, steps %+v, %d offered", page.Next, page.Steps, len(page.Starters))
			}
			if got := categoriesOf(t, f); len(got) != 0 {
				t.Errorf("there are %v", got)
			}
		})
	}
}

// Once a payment is filed in one of them, taking the set back would leave it pointing nowhere. The undo
// is refused as for any other category, and everything stays.
func TestUndoOfCategoriesThatAreUsed(t *testing.T) {
	f, area := open(t)
	kerneltest.Seed(t, f, kernel.Accounts, account("checking", "Checking", domain.TypeChecking))
	receipt, err := area.AddCategories(t.Context(), read(t, area).Starters)
	if err != nil {
		t.Fatal(err)
	}
	coffee := purchase("coffee", "checking", day(0))
	coffee.CategoryID = "starter-eating-out"
	add(t, f, kernel.EditRecords, func(tx *kernel.Tx) error { return kernel.Create(tx, kernel.Transactions, coffee) })
	before := f.Store.Dump()
	_, err = f.Undo(t.Context(), receipt)
	problem(t, err, "", kernel.ProblemUndo+string(kernel.InUse))
	if !errors.Is(err, kernel.ErrConflict) || !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Errorf("the undo says %v", err)
	}
}

func TestStartersAreForPeopleWhoMayAddThem(t *testing.T) {
	f, area := open(t)
	f.Identity.Become(domain.RoleViewer)
	if page := read(t, area); page.Starters != nil {
		t.Errorf("a viewer is offered %+v", page.Starters)
	}
	if _, err := area.AddCategories(t.Context(), []setup.Starter{{Key: "travel", Name: "Travel"}}); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a viewer: %v", err)
	}
}
