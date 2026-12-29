// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// TestSortCategoriesAndLeftoverGoalOfferUndo pins budgets-1 use F8: changing a category class
// in Sort categories or choosing a leftover goal in Finish month shows a confirmation message
// with Undo that reverts the change.
func TestSortCategoriesAndLeftoverGoalOfferUndo(t *testing.T) {
	t.Run("sort categories", func(t *testing.T) {
		app, api := household(t)
		s := open(t, app, api, "/budgets?open=categories")
		s.WaitFor("the categories", has(s, "Haircuts", "Now and then"))
		selects := s.QueryAll(`[role="dialog"] select`)
		if len(selects) != 4 {
			t.Fatalf("there are %d choices", len(selects))
		}
		selects[2].Change("fixed") // Haircuts
		s.WaitFor("saved toast with Undo", has(s, "Changes saved", "Undo"))
		s.Press("button", "Undo")
		s.WaitFor("class reverted", func() bool {
			for _, category := range kerneltest.All(t, app.Fixture, kernel.Categories) {
				if category.ID == "hair" {
					return category.CategoryClass == "flex"
				}
			}
			return false
		})
	})

	t.Run("leftover goal", func(t *testing.T) {
		app, api := household(t)
		spare(t, app)
		s := open(t, app, api, "/budgets?month=2026-02&open=close")
		s.WaitFor("leftover goal select", has(s, "Give it to a goal", "Emergency fund"))
		s.Field("Give it to a goal").Change("fund")
		s.WaitFor("saved toast with Undo", has(s, "Changes saved", "Undo"))
		s.Press("button", "Undo")
		s.WaitFor("goal rule reverted", func() bool {
			left, err := api.Leftover(t.Context(), "")
			return err == nil && !left.Rule.On && left.Rule.GoalID == ""
		})
	})
}
