// SPDX-License-Identifier: MIT

package categories_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The other device can use a category that this one removed or merged. What names it goes along, or has none.
func TestForgetACategoryThatIsGone(t *testing.T) {
	for _, c := range []struct{ name, to, parent, category, inside string }{
		{"merged", "rent", "food", "rent", "rent"},
		{"removed", "", "food", "", "food"},
		{"removed with what it was in", "", "nowhere", "", ""},
		{"merged into what is in it", "inside", "", "inside", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, _ := household(t)
			kerneltest.Seed(t, f, kernel.Categories, spending("inside", "Inside", "gone"))
			kerneltest.Seed(t, f, kernel.Transactions, row("late", today, "gone", -100))
			kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "b", Name: "Late", CategoryID: "gone", CategoryIDs: []string{"gone", "rent"},
				OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(1, "USD")})
			if _, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.forget", Needs: kernel.ManageMembers, Plan: func(tx *kernel.Tx) error {
				return categories.Forget(tx, "gone", c.to, c.parent)
			}}); err != nil {
				t.Fatal(err)
			}
			if got := stored(t, f, "inside"); got.ParentID != c.inside {
				t.Errorf("what was in it is in %q, want %q", got.ParentID, c.inside)
			}
			for _, p := range kerneltest.All(t, f, kernel.Transactions) {
				if p.ID == "late" && p.CategoryID != c.category {
					t.Errorf("the payment has the category %q, want %q", p.CategoryID, c.category)
				}
			}
			for _, b := range kerneltest.All(t, f, kernel.Budgets) {
				for _, id := range append(b.CategoryIDs, b.CategoryID) {
					if id == "gone" {
						t.Errorf("the budget still names it: %+v", b)
					}
				}
			}
		})
	}
}
