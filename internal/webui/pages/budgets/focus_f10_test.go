// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"strings"
	"testing"
)

// TestEditFocusesAmountAndAddFocusesCategory pins budgets-1 use F10:
// Edit budget begins in "Amount" (both direct ?edit= and from the budget drawer),
// while Add budget begins in "What is it for?".
func TestEditFocusesAmountAndAddFocusesCategory(t *testing.T) {
	t.Run("direct edit focuses amount", func(t *testing.T) {
		app, api := household(t)
		s := open(t, app, api, "/budgets?edit=food")
		s.WaitFor("edit form", func() bool { return s.Field("Amount").Value() == "600.00" })
		s.WaitFor("focus on amount", func() bool {
			return strings.HasSuffix(s.FocusedID(), "-amount")
		})
	})

	t.Run("edit from budget drawer focuses amount", func(t *testing.T) {
		app, api := household(t)
		s := open(t, app, api, "/budgets?open=food")
		s.WaitFor("budget drawer", has(s, "Set amount"))
		inDrawer(s, "Edit")
		s.WaitFor("edit form", func() bool { return s.Field("Amount").Value() == "600.00" })
		s.WaitFor("focus on amount", func() bool {
			return strings.HasSuffix(s.FocusedID(), "-amount")
		})
	})

	t.Run("add budget focuses category", func(t *testing.T) {
		app, api := household(t)
		s := open(t, app, api, "/budgets?open=new")
		s.WaitFor("add form", has(s, "What is it for?"))
		s.WaitFor("focus on categories", func() bool {
			return strings.HasSuffix(s.FocusedID(), "-categories")
		})
	})
}
