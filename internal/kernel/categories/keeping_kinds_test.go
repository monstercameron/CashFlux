// SPDX-License-Identifier: MIT

package categories_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A category goes back to the kind it had when something needs that, with everything in it, and only then.
func TestKeepKinds(t *testing.T) {
	const incomes = `{"budgetIncomeCategoryIds":["trip"]}`
	wants := func(c domain.Category) domain.Category { c.Need = domain.NeedWant; return c }
	fund := domain.Goal{ID: "g", Name: "Tires", IsSinkingFund: true, CategoryID: "trip", TargetAmount: money.New(400_00, "USD"), CurrentAmount: money.New(0, "USD")}
	spent := []domain.Transaction{row("t", day(2026, 3, 1), "hotel", -10_00)}
	came := []domain.Transaction{row("t", day(2026, 3, 1), "hotel", 10_00)}
	saving := domain.Budget{ID: "b", Name: "Week", CategoryID: "trip", Direction: domain.DirectionSave, Period: domain.PeriodMonthly, Limit: money.New(100_00, "USD")}
	limit := saving
	limit.Direction = ""
	toIncome := []domain.Category{income("trip", "Trips", ""), income("hotel", "Hotels", "trip"), income("pay", "Pay", ""), spending("fun", "Fun", "")}
	toSpending := []domain.Category{spending("trip", "Trips", ""), spending("hotel", "Hotels", "trip"), income("pay", "Pay", "")}
	wasSpending := []domain.Category{wants(spending("trip", "Trips", "")), wants(spending("hotel", "Hotels", "trip"))}
	wasIncome := []domain.Category{income("trip", "Trips", ""), income("hotel", "Hotels", "trip")}
	moved := []domain.Category{income("trip", "Trips", "pay"), income("hotel", "Hotels", "trip"), income("pay", "Pay", ""), spending("fun", "Fun", "")}
	from := func(parent string) []domain.Category {
		return []domain.Category{spending("trip", "Trips", parent), spending("hotel", "Hotels", "trip")}
	}
	with := func(all []domain.Category, more domain.Category) []domain.Category {
		return append(slices.Clone(all), more)
	}
	inNew := []domain.Transaction{row("t", day(2026, 3, 1), "new", -10_00)}
	const turned, back = "trip income / hotel income", "trip expense want / hotel expense want"
	for name, test := range map[string]struct {
		now, before []domain.Category
		rows        []domain.Transaction
		goals       []domain.Goal
		budgets     []domain.Budget
		prefs       string
		want        string
	}{
		"nothing uses it":                         {now: toIncome, before: wasSpending, want: turned},
		"money came in":                           {now: toIncome, before: wasSpending, rows: came, want: turned},
		"a budget for saving":                     {now: toIncome, before: wasSpending, budgets: []domain.Budget{saving}, want: turned},
		"a purchase":                              {now: toIncome, before: wasSpending, rows: spent, want: back},
		"a fund":                                  {now: toIncome, before: wasSpending, goals: []domain.Goal{fund}, want: back},
		"a budget":                                {now: toIncome, before: wasSpending, budgets: []domain.Budget{limit}, want: back},
		"a purchase, and it counts as income":     {now: toIncome, before: wasSpending, rows: spent, prefs: incomes, want: turned},
		"a fund, and it counts as income":         {now: toIncome, before: wasSpending, goals: []domain.Goal{fund}, prefs: incomes, want: turned},
		"it counts as income":                     {now: toSpending, before: wasIncome, prefs: incomes, want: turned},
		"it counts as income, and has a purchase": {now: toSpending, before: wasIncome, rows: spent, prefs: incomes, want: "trip expense / hotel expense"},
		"it was moved into income":                {now: moved, before: from("fun"), rows: spent, want: "trip expense in fun / hotel expense"},
		"it was moved, and its place is gone":     {now: moved, before: from("gone"), rows: spent, want: "trip expense / hotel expense"},
		"something new is in it":                  {now: with(toIncome, wants(spending("new", "New", "hotel"))), before: wasSpending, want: turned + " / new income in hotel"},
		"something new, with a purchase":          {now: with(toIncome, spending("new", "New", "hotel")), before: wasSpending, rows: inNew, want: back + " / new expense in hotel"},
		"something new, and it needs both":        {now: with(toIncome, spending("new", "New", "hotel")), before: wasSpending, rows: inNew, prefs: incomes, want: turned + " / new expense"},
		"something new for income":                {now: with(toSpending, income("new", "New", "hotel")), before: wasIncome, want: "trip expense / hotel expense / new expense in hotel"},
		"it is gone":                              {now: toIncome[2:], before: wasSpending, rows: spent, want: ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := kerneltest.New(t)
			kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "bank", Name: "Checking", Currency: "USD"})
			kerneltest.Seed(t, f, kernel.Categories, test.now...)
			kerneltest.Seed(t, f, kernel.Transactions, test.rows...)
			kerneltest.Seed(t, f, kernel.Goals, test.goals...)
			kerneltest.Seed(t, f, kernel.Budgets, test.budgets...)
			if test.prefs != "" {
				f.Store.Write(t, "settingskv", "cashflux:prefs", test.prefs)
			}
			if test.prefs != "" && strings.HasPrefix(test.want, turned) && test.rows != nil && test.rows[0].CategoryID != "new" {
				f.Broken("nobody can say which kind is right", integrity.CheckCategoryDirection)
			}
			if _, err := writes(t, f, func(tx *kernel.Tx) error { return categories.KeepKinds(tx, test.before) }); err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, id := range []string{"trip", "hotel", "new"} {
				for _, c := range kerneltest.All(t, f, kernel.Categories) {
					if c.ID != id {
						continue
					}
					line := strings.TrimSpace(fmt.Sprintf("%s %s %s", c.ID, c.Kind, c.Need))
					if id == "new" && c.ParentID != "" {
						line += " in " + c.ParentID
					}
					if id == "trip" && c.ParentID != "" && !slices.ContainsFunc(test.now, func(was domain.Category) bool { return was.ID == id && was.ParentID == c.ParentID }) {
						line += " in " + c.ParentID
					}
					got = append(got, line)
				}
			}
			if out := strings.Join(got, " / "); out != test.want {
				t.Errorf("the categories are %q, want %q", out, test.want)
			}
		})
	}
}
