// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// TestDeletedOrUnknownCategoryNeverBecomesNewCategory pins budgets-1 garbage G6:
// an unknown category in the address or a category deleted while Add budget is open leaves the
// field empty with a message and never creates a category named after its ID.
func TestDeletedOrUnknownCategoryNeverBecomesNewCategory(t *testing.T) {
	t.Run("unknown category in address", func(t *testing.T) {
		app, api := household(t)
		beforeCats := len(kerneltest.All(t, app.Fixture, kernel.Categories))
		s := open(t, app, api, "/budgets?open=new&category=gone")
		s.WaitFor("gone category notice", has(s, "That category is gone. Choose another."))
		if got := s.Field("What is it for?").Value(); got != "" {
			t.Errorf("What is it for? = %q, want empty", got)
		}
		if strings.Contains(s.Text(), "Count it in") {
			t.Errorf("unknown category still offers Count it in: %s", s.Text())
		}
		enter(s, "Amount", "12")
		inDrawer(s, "Add budget")
		s.Rest()
		if cats := kerneltest.All(t, app.Fixture, kernel.Categories); len(cats) != beforeCats {
			t.Errorf("categories changed from %d to %d: %+v", beforeCats, len(cats), cats)
		}
		for _, c := range kerneltest.All(t, app.Fixture, kernel.Categories) {
			if c.Name == "gone" {
				t.Errorf("created garbage category named %q", c.Name)
			}
		}
	})

	t.Run("category deleted while form is open", func(t *testing.T) {
		app, api := household(t)
		beforeCats := len(kerneltest.All(t, app.Fixture, kernel.Categories))
		beforeBudgets := len(current(t, api).Budgets)
		s := open(t, app, api, "/budgets?open=new&category=car")
		s.WaitFor("car selected", func() bool { return s.Field("What is it for?").Value() != "" })
		enter(s, "Amount", "44")

		// Delete "car" while the Add budget form stays open.
		if _, err := app.Do(t.Context(), kernel.Command{Name: "test.deleteCat", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			_, err := kernel.Delete(tx, kernel.Categories, "car")
			return err
		}}); err != nil {
			t.Fatal(err)
		}
		s.WaitFor("field does not keep raw id", func() bool {
			return s.Field("What is it for?").Value() != "car"
		})
		inDrawer(s, "Add budget")
		s.Rest()

		var names []string
		for _, c := range kerneltest.All(t, app.Fixture, kernel.Categories) {
			names = append(names, c.Name)
		}
		if slices.Contains(names, "car") || len(names) >= beforeCats {
			t.Errorf("categories after deleting car and saving = %v (before=%d)", names, beforeCats)
		}
		if got := len(current(t, api).Budgets); got != beforeBudgets {
			t.Errorf("budgets = %d, want %d (refused); page: %s", got, beforeBudgets, s.Text())
		}
		if !strings.Contains(s.Text(), "That category is gone") && !strings.Contains(s.Text(), "Choose a spending category") {
			t.Errorf("expected refusal message after deleting car; page: %s", s.Text())
		}
	})
}
