// SPDX-License-Identifier: MIT

package categories

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// What would not fit the kind of a category after a change.
const (
	RuleSpends  = "categories.rule.spends"  // what spends from a category for income, and that category
	RuleSpent   = "categories.rule.spent"   // a category for income with spending in it
	RuleIncomes = "categories.rule.incomes" // a category for spending that counts as income
)

// spends reports whether a transaction takes money out of one of the categories, itself or with a line. Money
// back does not: it loses its mark while its category is for income.
func spends(t domain.Transaction, in func(id string) bool) bool {
	if t.IsTransfer() || t.Amount.IsPositive() {
		return false
	}
	return in(t.CategoryID) || slices.ContainsFunc(t.Splits, func(s domain.CategorySplit) bool { return in(s.CategoryID) })
}

// billSpends reports whether a bill takes money out of its category.
func billSpends(bill domain.Recurring) bool {
	return !domain.CategoryFits(domain.KindIncome, bill.Amount.IsPositive(), false)
}

// fitting finds what takes money out of a category for income, or counts one for spending as income.
type fitting struct {
	r       kernel.Reader
	touched kernel.Touched
	all     map[string]domain.Category
	out     []kernel.Breach
}

// kinds returns what does not fit the kind of a category, among the categories that were touched and the
// records that name one.
func kinds(r kernel.Reader, touched kernel.Touched) ([]kernel.Breach, error) {
	f := fitting{r: r, touched: touched}
	var err error
	if f.all, err = kernel.ByID(r, kernel.Categories); err != nil {
		return nil, err
	}
	for _, look := range []func() error{f.transactions, f.bills, f.goals, f.budgets, f.incomes} {
		if err := look(); err != nil {
			return nil, err
		}
	}
	return f.out, nil
}

// income reports whether a category is for income.
func (f *fitting) income(id string) bool {
	c, there := f.all[id]
	return there && kindOf(c) == Income
}

// turned reports whether a category that was touched is for income.
func (f *fitting) turned(id string) bool {
	return f.income(id) && slices.Contains(f.touched.IDs(kernel.Categories.Table()), id)
}

func (f *fitting) add(code string, record kernel.RecordRef, categoryID string, args ...any) {
	f.out = append(f.out, kernel.Breach{
		Problem: kernel.Problem{Field: "kind", Code: code, Args: args},
		Records: []kernel.RecordRef{record, kernel.RefOf(kernel.Categories, categoryID)},
	})
}

func (f *fitting) transactions() error {
	check := func(t domain.Transaction, in func(string) bool) {
		if !spends(t, in) {
			return
		}
		for _, id := range named(t) {
			if in(id) {
				f.add(RuleSpent, kernel.RefOf(kernel.Transactions, t.ID), id, f.all[id].Name)
			}
		}
	}
	for _, id := range f.touched.IDs(kernel.Transactions.Table()) {
		if t, there, err := kernel.Get(f.r, kernel.Transactions, id); err != nil {
			return err
		} else if there {
			check(t, f.income)
		}
	}
	if !slices.ContainsFunc(f.touched.IDs(kernel.Categories.Table()), f.income) {
		return nil
	}
	return kernel.Each(f.r, kernel.Transactions, func(t domain.Transaction) error {
		check(t, f.turned)
		return nil
	})
}

func (f *fitting) bills() error {
	if !f.touched.Any(kernel.Recurring.Table(), kernel.Categories.Table()) {
		return nil
	}
	bills, err := kernelread.Recurring(f.r)
	for _, bill := range bills {
		if billSpends(bill) && f.income(bill.CategoryID) {
			f.add(RuleSpends, kernel.RefOf(kernel.Recurring, bill.ID), bill.CategoryID, bill.Label, f.all[bill.CategoryID].Name)
		}
	}
	return err
}

func (f *fitting) goals() error {
	if !f.touched.Any(kernel.Goals.Table(), kernel.Categories.Table()) {
		return nil
	}
	goals, err := kernel.List(f.r, kernel.Goals)
	for _, goal := range goals {
		if goal.IsSinkingFund && f.income(goal.CategoryID) {
			f.add(RuleSpends, kernel.RefOf(kernel.Goals, goal.ID), goal.CategoryID, goal.Name, f.all[goal.CategoryID].Name)
		}
	}
	return err
}

func (f *fitting) budgets() error {
	if !f.touched.Any(kernel.Budgets.Table(), kernel.Categories.Table()) {
		return nil
	}
	budgets, err := kernel.List(f.r, kernel.Budgets)
	for _, budget := range budgets {
		if budget.Direction == domain.DirectionSave {
			continue // it may count what comes in
		}
		for _, id := range budget.TrackedCategoryIDs() {
			if f.income(id) {
				f.add(RuleSpends, kernel.RefOf(kernel.Budgets, budget.ID), id, budget.Name, f.all[id].Name)
			}
		}
	}
	return err
}

// incomes looks at the categories that the budgets and the tax estimate take for income.
func (f *fitting) incomes() error {
	if !f.touched.Any(kernel.SettingValues.Table(), kernel.Categories.Table()) {
		return nil
	}
	b := &books{r: f.r}
	all, err := kernel.List(f.r, kernel.Categories)
	if err != nil {
		return err
	}
	b.nest(all)
	uses, err := b.uses()
	if err != nil {
		return err
	}
	for _, c := range b.all {
		source := slices.ContainsFunc(uses[c.ID], func(use Use) bool { return use.Kind == UsedByIncome || use.Kind == UsedByTaxes })
		if source && kindOf(c) == Spending {
			f.out = append(f.out, kernel.Breach{
				Problem: kernel.Problem{Field: "kind", Code: RuleIncomes, Args: []any{c.Name}},
				Records: []kernel.RecordRef{
					kernel.RefOf(kernel.Categories, c.ID), {Table: kernel.SettingValues.Table(), ID: kernelread.PreferencesKey}, {Table: kernel.SettingValues.Table(), ID: taxKey},
				},
			})
		}
	}
	return nil
}
