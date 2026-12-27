// SPDX-License-Identifier: MIT

package categories_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

// kept is a household whose commands keep the rules between categories and what uses them.
func kept(t *testing.T) *kerneltest.Fixture {
	t.Helper()
	f := kerneltest.New(t, func(c *kernel.Config) { c.Invariants = categories.Invariants() })
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "bank", Name: "Checking", Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Categories, spending("food", "Food", ""), spending("shop", "Groceries", "food"), spending("fun", "Fun", ""), income("pay", "Pay", ""))
	return f
}

// writes runs a command that puts records as they are, as an import or an assistant could.
func writes(t *testing.T, f *kerneltest.Fixture, plan func(tx *kernel.Tx) error) (kernel.Receipt, error) {
	t.Helper()
	return f.Do(t.Context(), kernel.Command{Name: "test.write", Needs: kernel.EditRecords, Plan: plan})
}

func puts[T any](c kernel.Collection[T], values ...T) func(tx *kernel.Tx) error {
	return func(tx *kernel.Tx) error {
		for _, v := range values {
			if err := kernel.Put(tx, c, v); err != nil {
				return err
			}
		}
		return nil
	}
}

// broken returns the first problem of an error with what it names.
func broken(t *testing.T, err error) (string, []any) {
	t.Helper()
	var invalid *kernel.InvalidError
	if err != nil && !errors.As(err, &invalid) {
		t.Fatal(err)
	}
	if invalid == nil {
		return "", nil
	}
	return invalid.Problems[0].Code, invalid.Problems[0].Args
}

func TestNoCommandLeavesCategoriesThatDoNotFit(t *testing.T) {
	bill := func(category string, cents int64) domain.Recurring {
		return domain.Recurring{ID: "gym", Label: "Gym", AccountID: "bank", CategoryID: category, Amount: money.New(cents, "USD"), Cadence: domain.CadenceMonthly}
	}
	budget := domain.Budget{ID: "b", Name: "Week", CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(100_00, "USD")}
	saving := budget
	saving.CategoryID, saving.Direction = "pay", domain.DirectionSave
	unfit := budget
	unfit.CategoryID = "pay"
	fund := domain.Goal{ID: "g", Name: "Tires", IsSinkingFund: true, CategoryID: "pay"}
	split := row("t", day(2026, 3, 1), "", -10_00)
	split.Splits = []domain.CategorySplit{{CategoryID: "food", Amount: money.New(-4_00, "USD")}, {CategoryID: "pay", Amount: money.New(-6_00, "USD")}}
	arrives := row("t", day(2026, 3, 1), "pay", 10_00)
	for _, test := range []struct {
		name  string
		plan  func(tx *kernel.Tx) error
		code  string
		first any // what the sentence begins with
	}{
		{"a circle", puts(kernel.Categories, spending("food", "Food", "shop")), categories.RuleCircle, "Food"},
		{"itself", puts(kernel.Categories, spending("fun", "Fun", "fun")), categories.RuleCircle, "Fun"},
		{"another kind than what is above", puts(kernel.Categories, income("shop", "Groceries", "food")), categories.RuleKind, "Groceries"},
		{"another kind than what is below", puts(kernel.Categories, income("food", "Food", "")), categories.RuleKind, "Groceries"},
		{"the whole branch", puts(kernel.Categories, income("food", "Food", ""), income("shop", "Groceries", "food")), "", nil},
		{"a second one of a name", puts(kernel.Categories, spending("other", "FUN ", "")), "", nil}, // an import may bring it
		{"spending in one for income", puts(kernel.Transactions, row("t", day(2026, 3, 1), "pay", -10_00)), categories.RuleSpent, "Pay"},
		{"a line of a split", puts(kernel.Transactions, split), categories.RuleSpent, "Pay"},
		{"what comes in", puts(kernel.Transactions, arrives), "", nil},
		{"a bill", puts(kernel.Recurring, bill("pay", -45_00)), categories.RuleSpends, "Gym"},
		{"regular income", puts(kernel.Recurring, bill("pay", 45_00)), "", nil},
		{"a fund", puts(kernel.Goals, fund), categories.RuleSpends, "Tires"},
		{"a budget", puts(kernel.Budgets, unfit), categories.RuleSpends, "Week"},
		{"a budget for saving", puts(kernel.Budgets, saving), "", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := writes(t, kept(t), test.plan)
			code, args := broken(t, err)
			if code != test.code || code != "" && args[0] != test.first {
				t.Errorf("got %q %v, want %q %v", code, args, test.code, test.first)
			}
		})
	}
}

// The kind of a category that is used already.
func TestAUsedCategoryKeepsItsKind(t *testing.T) {
	f := kept(t)
	if _, err := writes(t, f, puts(kernel.Transactions, row("t", day(2026, 3, 1), "fun", -10_00))); err != nil {
		t.Fatal(err)
	}
	_, err := writes(t, f, puts(kernel.Categories, income("fun", "Fun", "")))
	if code, args := broken(t, err); code != categories.RuleSpent || args[0] != "Fun" {
		t.Errorf("with spending in it: %q %v", code, args)
	}

	counted := prefs.Default()
	counted.BudgetIncomeCategoryIDs = []string{"pay"}
	if _, err := writes(t, f, func(tx *kernel.Tx) error {
		raw, err := json.Marshal(counted)
		return errors.Join(err, kernel.SetValue(tx, kernel.SettingValues, kernelread.PreferencesKey, string(raw)))
	}); err != nil {
		t.Fatal(err)
	}
	_, err = writes(t, f, puts(kernel.Categories, spending("pay", "Pay", "")))
	if code, args := broken(t, err); code != categories.RuleIncomes || args[0] != "Pay" {
		t.Errorf("counted as income by the budgets: %q %v", code, args)
	}
}

// Books of an earlier version with a circle, a wrong kind and two of a name.
func TestOldCategoriesThatDoNotFitStayUsable(t *testing.T) {
	f := kept(t)
	kerneltest.Seed(t, f, kernel.Categories, spending("one", "One", "two"), spending("two", "Two", "one"), spending("three", "Three", "one"), income("odd", "Odd", "food"), spending("fun2", "Fun", ""))
	colored := func(c domain.Category) domain.Category { c.Color = "#123456"; return c }
	if _, err := writes(t, f, puts(kernel.Categories, colored(spending("one", "One", "two")), colored(spending("three", "Three", "one")), colored(income("odd", "Odd", "food")), colored(spending("fun2", "Fun", "")))); err != nil {
		t.Errorf("a change that makes nothing worse is refused: %v", err)
	}
	mended, err := writes(t, f, puts(kernel.Categories, spending("one", "One", "")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Undo(t.Context(), mended); err != nil {
		t.Errorf("the undo right after a repair is refused: %v", err)
	}
}

// Another category took the name since.
func TestAnUndoGivesNoNameTwice(t *testing.T) {
	f := kept(t)
	freed, err := writes(t, f, puts(kernel.Categories, spending("fun", "Hobbies", "")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writes(t, f, puts(kernel.Categories, spending("new", "fun", ""))); err != nil {
		t.Fatal(err)
	}
	_, err = f.Undo(t.Context(), freed)
	if code, args := broken(t, err); code != categories.RuleName || args[0] != "Fun" {
		t.Errorf("got %q %v", code, args)
	}
}
