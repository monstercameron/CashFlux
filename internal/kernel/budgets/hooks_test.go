// SPDX-License-Identifier: MIT

package budgets_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// An Undo is refused only when it makes two budgets the same that no form would have let through: one that comes
// back beside another that was added since, or two that formulas cannot tell apart.
func TestAnUndoMakesNoTwoBudgetsTheSame(t *testing.T) {
	ctx := t.Context()
	add := func(api budgets.API, d budgets.Draft) error { _, err := api.Add(ctx, d); return err }
	other := func(id string, change func(*budgets.Draft)) budgets.Draft {
		d := draft("groceries", 9000)
		d.ID, d.Name = id, id
		change(&d)
		return d
	}
	edit := func(api budgets.API, id string, change func(*budgets.Draft)) (kernel.Receipt, error) {
		f := form(t, api, id, kerneltest.Now)
		change(&f.Draft)
		return api.Edit(ctx, budgets.Edit{Draft: f.Draft, Stamp: f.Stamp})
	}
	for name, c := range map[string]struct {
		do    func(api budgets.API) (undone kernel.Receipt, err error)
		wants []string
	}{
		"back beside a new one": {func(api budgets.API) (kernel.Receipt, error) {
			gone, err := api.Remove(ctx, "groceries-budget", form(t, api, "groceries-budget", kerneltest.Now).Stamp)
			if err != nil {
				return gone, err
			}
			return gone, add(api, other("again", func(*budgets.Draft) {}))
		}, []string{budgets.RuleDuplicate}},
		"back to a rhythm that another one has": {func(api budgets.API) (kernel.Receipt, error) {
			first, err := edit(api, "groceries-budget", func(d *budgets.Draft) { d.Period = budgets.Yearly })
			if err != nil {
				return first, err
			}
			return first, add(api, other("again", func(*budgets.Draft) {}))
		}, nil},
		"back to a name that another one has": {func(api budgets.API) (kernel.Receipt, error) {
			first, err := edit(api, "groceries-budget", func(d *budgets.Draft) { d.Name = "Food" })
			if err != nil {
				return first, err
			}
			return first, add(api, other("fun", func(d *budgets.Draft) { d.CategoryIDs, d.Name = []string{"fun"}, "groceries" }))
		}, []string{budgets.RuleFormulaName}},
	} {
		t.Run(name, func(t *testing.T) {
			f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions, c.Invariants = budgets.Reactions(), budgets.Invariants() })
			kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "groceries", Name: "Groceries", Kind: domain.KindExpense}, domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense})
			api := budgets.New(f.Kernel)
			if err := add(api, draft("groceries", 40000)); err != nil {
				t.Fatal(err)
			}
			undone, err := c.do(api)
			if err != nil {
				t.Fatal(err)
			}
			before := kerneltest.All(t, f, kernel.Budgets)
			_, err = f.Undo(ctx, undone)
			if got := codes(err); !slices.Equal(got, c.wants) || err != nil && len(c.wants) == 0 {
				t.Fatalf("Undo says %v, want %v", err, c.wants)
			}
			if after := kerneltest.All(t, f, kernel.Budgets); err != nil && len(after) != len(before) {
				t.Errorf("a refused Undo left %+v", after)
			}
		})
	}
}
