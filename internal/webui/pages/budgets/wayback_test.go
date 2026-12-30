// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
)

// TestFormWayBack pins budgets-1 use F7: saving or cancelling Edit or Move money opened from a
// budget drawer returns to that drawer so Browser Back closes it instead of reopening the form,
// and choices in the address are kept.
func TestFormWayBack(t *testing.T) {
	t.Run("save edit from drawer then Back closes drawer", func(t *testing.T) {
		app, api := household(t)
		s := open(t, app, api, "/budgets?month=2026-02")
		s.WaitFor("list", has(s, "Food"))
		s.Router().Navigate("/budgets?month=2026-02&open=food")
		s.WaitFor("budget drawer", has(s, "$38 over."))
		inDrawer(s, "Edit")
		s.WaitFor("edit form", has(s, "Edit budget"))
		enter(s, "Amount", "650")
		inDrawer(s, "Save changes")
		s.WaitFor("back at budget drawer", has(s, "Set amount", "$650.00"))
		if got := s.Router().PeekQuery("open"); got != "food" || s.Router().PeekQuery("month") != "2026-02" {
			t.Fatalf("after Save, open=%q edit=%q month=%q", got, s.Router().PeekQuery("edit"), s.Router().PeekQuery("month"))
		}
		s.Router().Back()
		s.Flush()
		if got := s.Router().PeekQuery("edit"); got != "" {
			t.Errorf("after Back, edit=%q (reopened form), want empty", got)
		}
		if got := s.Router().PeekQuery("open"); got != "" {
			t.Errorf("after Back, open=%q, want empty", got)
		}
		if got := s.Router().PeekQuery("month"); got != "2026-02" {
			t.Errorf("after Back, month=%q, want 2026-02", got)
		}
	})

	t.Run("cancel edit from drawer then Back closes drawer", func(t *testing.T) {
		app, api := household(t)
		s := open(t, app, api, "/budgets?view=year&year=2026&month=2026-02")
		s.WaitFor("year", has(s, "Budgets in 2026"))
		s.Router().Navigate("/budgets?view=year&year=2026&month=2026-02&open=food")
		s.WaitFor("budget drawer", has(s, "$38 over."))
		inDrawer(s, "Edit")
		s.WaitFor("edit form", has(s, "Edit budget"))
		inDrawer(s, "Cancel")
		s.WaitFor("back at budget drawer", has(s, "$38 over."))
		if got := s.Router().PeekQuery("open"); got != "food" || s.Router().PeekQuery("view") != "year" || s.Router().PeekQuery("year") != "2026" {
			t.Fatalf("after Cancel, open=%q view=%q year=%q", got, s.Router().PeekQuery("view"), s.Router().PeekQuery("year"))
		}
		s.Router().Back()
		s.Flush()
		if got := s.Router().PeekQuery("edit"); got != "" {
			t.Errorf("after Back, edit=%q (reopened form), want empty", got)
		}
		if got := s.Router().PeekQuery("open"); got != "" {
			t.Errorf("after Back, open=%q, want empty", got)
		}
	})

	t.Run("cancel move money from drawer then Back closes drawer", func(t *testing.T) {
		app, api := household(t)
		spare(t, app)
		s := open(t, app, api, "/budgets?month=2026-02")
		s.WaitFor("list", has(s, "Food"))
		s.Router().Navigate("/budgets?month=2026-02&open=food")
		s.WaitFor("budget drawer", has(s, "$38 over."))
		inDrawer(s, "Move money here")
		s.WaitFor("move form", has(s, "Move money to Food"))
		inDrawer(s, "Cancel")
		s.WaitFor("back at budget drawer", has(s, "$38 over."))
		s.Router().Back()
		s.Flush()
		if got := s.Router().PeekQuery("cover"); got != "" {
			t.Errorf("after Back, cover=%q (reopened form), want empty", got)
		}
		if got := s.Router().PeekQuery("open"); got != "" {
			t.Errorf("after Back, open=%q, want empty", got)
		}
	})

	t.Run("direct edit deep link replaces with record drawer", func(t *testing.T) {
		app, api := household(t)
		s := open(t, app, api, "/budgets?edit=food")
		s.WaitFor("edit form", func() bool { return s.Field("Amount").Value() == "600.00" })
		inDrawer(s, "Cancel")
		s.WaitFor("budget drawer", has(s, "Set amount"))
		if got := s.Router().PeekQuery("open"); got != "food" || s.Router().PeekQuery("edit") != "" {
			t.Errorf("after Cancel on direct edit, open=%q edit=%q", got, s.Router().PeekQuery("edit"))
		}
		_ = budgets.Monthly
	})

	t.Run("cross on edit from drawer returns to record and Back closes drawer", func(t *testing.T) {
		app, api := household(t)
		s := open(t, app, api, "/budgets?month=2026-02")
		s.WaitFor("list", has(s, "Food"))
		s.Router().Navigate("/budgets?month=2026-02&open=food")
		s.WaitFor("budget drawer", has(s, "$38 over."))
		inDrawer(s, "Edit")
		s.WaitFor("edit form", has(s, "Edit budget"))
		s.Press("button", "Close")
		s.WaitFor("back at budget drawer", has(s, "$38 over."))
		if got := s.Router().PeekQuery("open"); got != "food" || s.Router().PeekQuery("edit") != "" {
			t.Fatalf("after Close, open=%q edit=%q, want open=food", got, s.Router().PeekQuery("edit"))
		}
		s.Router().Back()
		s.Flush()
		if got := s.Router().PeekQuery("open"); got != "" {
			t.Errorf("after Back, open=%q, want empty", got)
		}
	})

	t.Run("cross on move money from drawer returns to record and Back closes drawer", func(t *testing.T) {
		app, api := household(t)
		spare(t, app)
		s := open(t, app, api, "/budgets?month=2026-02")
		s.WaitFor("list", has(s, "Food"))
		s.Router().Navigate("/budgets?month=2026-02&open=food")
		s.WaitFor("budget drawer", has(s, "$38 over."))
		inDrawer(s, "Move money here")
		s.WaitFor("move form", has(s, "Move money to Food"))
		s.Press("button", "Close")
		s.WaitFor("back at budget drawer", has(s, "$38 over."))
		if got := s.Router().PeekQuery("open"); got != "food" || s.Router().PeekQuery("cover") != "" {
			t.Fatalf("after Close, open=%q cover=%q, want open=food", got, s.Router().PeekQuery("cover"))
		}
		s.Router().Back()
		s.Flush()
		if got := s.Router().PeekQuery("open"); got != "" {
			t.Errorf("after Back, open=%q, want empty", got)
		}
	})

	t.Run("direct edit cross closes completely", func(t *testing.T) {
		app, api := household(t)
		s := open(t, app, api, "/budgets?edit=food")
		s.WaitFor("edit form", func() bool { return s.Field("Amount").Value() == "600.00" })
		s.Press("button", "Close")
		s.WaitFor("closed", func() bool { return s.Router().PeekQuery("edit") == "" && s.Router().PeekQuery("open") == "" })
	})
}
