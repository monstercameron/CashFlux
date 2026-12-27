// SPDX-License-Identifier: MIT

package setup

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/catname"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// starters are the categories a new household is offered, in the order to show them. There is no
// "Other" for spending: a payment nobody is sure about has to stay without a category, and be asked
// about.
var starters = []Starter{
	{Key: "salary", Name: "Salary", Income: true},
	{Key: "other-income", Name: "Other income", Income: true},
	{Key: "housing", Name: "Housing"},
	{Key: "utilities", Name: "Utilities"},
	{Key: "groceries", Name: "Groceries"},
	{Key: "eating-out", Name: "Eating out"},
	{Key: "transport", Name: "Transport"},
	{Key: "health", Name: "Health"},
	{Key: "insurance", Name: "Insurance"},
	{Key: "shopping", Name: "Shopping"},
	{Key: "entertainment", Name: "Entertainment"},
	{Key: "travel", Name: "Travel"},
}

// starterID begins the id of every category of the set. The ids are the same on every device, so that
// two devices that both add the set have one of each after they are combined.
const starterID = "starter-"

// carriers are the kinds of record that name a category. With one of them a household is in use, and
// having no categories is how it is kept.
var carriers = []string{kernel.Transactions.Table(), kernel.Budgets.Table(), kernel.Rules.Table()}

func (f facts) inUse() bool {
	return slices.ContainsFunc(carriers, func(table string) bool { return f.records[table] > 0 })
}

func (s service) AddCategories(ctx context.Context, picked []Starter) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "setup.addCategories", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		// Like the other commands, it changes nothing in a household that cannot be read.
		if _, err := read(tx); err != nil {
			return err
		}
		there, err := kernel.List(tx, kernel.Categories)
		if err != nil {
			return err
		}
		fresh, err := picksOf(picked)
		if err != nil || slices.ContainsFunc(there, func(c domain.Category) bool { return strings.HasPrefix(c.ID, starterID) }) {
			return err
		}
		for _, c := range fresh {
			if len(catname.FindByName(there, c.Name)) > 0 {
				continue
			}
			if err := kernel.Create(tx, kernel.Categories, c); err != nil {
				return err
			}
		}
		return nil
	}})
}

// starterNeeds are the starter category keys that represent essential needs in a 50/30/20 plan,
// independent of CategoryClass so "One amount" (Flex) is unchanged.
var starterNeeds = map[string]bool{
	"housing":   true,
	"utilities": true,
	"groceries": true,
	"transport": true,
	"insurance": true,
	"health":    true,
	"debt":      true,
}

// picksOf returns the categories somebody picked, or what is wrong with them.
func picksOf(picked []Starter) ([]domain.Category, error) {
	var problems kernel.Problems
	if len(picked) == 0 {
		problems.Add("", ProblemNoCategory)
	}
	var out []domain.Category
	for _, p := range picked {
		name, id := strings.TrimSpace(p.Name), starterID+p.Key
		at := slices.IndexFunc(starters, func(s Starter) bool { return s.Key == p.Key })
		switch {
		case at < 0 || slices.ContainsFunc(out, func(c domain.Category) bool { return c.ID == id }):
			problems.Add("", ProblemStarter)
			continue
		case name == "":
			problems.Add(p.Key, ProblemCategoryName)
		case len(catname.FindByName(out, name)) > 0:
			problems.Add(p.Key, ProblemCategoryTwice, name)
		}
		kind := domain.KindExpense
		if starters[at].Income {
			kind = domain.KindIncome
		}
		need := domain.NeedUnset
		if kind == domain.KindExpense && starterNeeds[p.Key] {
			need = domain.NeedNeed
		}
		out = append(out, domain.Category{ID: id, Name: name, Kind: kind, Need: need})
	}
	return out, problems.Err()
}
