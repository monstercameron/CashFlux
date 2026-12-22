// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package todo_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
)

func TestAddWithDetails(t *testing.T) {
	app, api := household(t, task("Buy filters"))
	s := open(t, app, api, "/todo?member=ana&priority=high&account=checking")
	s.WaitFor("the page's menu", func() bool { return len(s.QueryAll("[data-menu]")) > 0 })
	s.User.Click(s.QueryAll("[data-menu]")[0])
	s.Press("menuitem", "Add with details")
	s.Press("button", "Add to-do")
	s.WaitFor("the missing title", func() bool { return len(s.QueryAll(`[aria-invalid="true"]`)) == 1 })
	s.Fill("What needs doing", "Call the bank")
	s.Fill("Day", today.AddDate(0, 0, 2).Format(time.DateOnly))
	s.Press("button", "Add to-do")
	s.WaitFor("the message", has(s, "To-do added"))
	s.WaitFor("the drawer to close", closed(s))
	// It has what the page showed, so it is in sight.
	for _, want := range []string{"Call the bank", "Due Friday", "Important", "About Everyday checking", "For Ana"} {
		s.WaitFor(want, has(s, want))
	}
	s.Press("button", "Undo")
	s.WaitFor("the to-do to go", lacks(s, "Call the bank"))
}

func TestOtherPagesFillInTheForm(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/todo?open=new&account=checking&title=Ask+about+fees&note=Twice+already")
	if got := s.Field("What needs doing").Value(); got != "Ask about fees" {
		t.Errorf("title %q", got)
	}
	if got := s.Field("Note").Value(); got != "Twice already" {
		t.Errorf("note %q", got)
	}
}

func TestEditAndConflict(t *testing.T) {
	app, api := household(t, task("Pay the bill", due(0), every(tasks.Monthly)))
	s := open(t, app, api, "/todo")
	choose(s, "Pay the bill", "Edit")
	s.Fill("What needs doing", "Pay the water bill")
	s.Press("button", "Save to-do")
	s.WaitFor("the message", has(s, "To-do saved"))
	s.WaitFor("the new title", has(s, "Pay the water bill is due today."))
	s.WaitFor("the drawer to close", closed(s))

	choose(s, "Pay the water bill", "Edit")
	s.Fill("What needs doing", "Pay for water")
	before, err := api.Open(t.Context(), "pay")
	if err != nil {
		t.Fatal(err)
	}
	before.Title = "Pay the plumber"
	if _, err := api.Edit(t.Context(), before.Edit); err != nil {
		t.Fatal(err)
	}
	s.Press("button", "Save to-do")
	s.Press("button", "Use mine")
	s.WaitFor("my version", has(s, "Pay for water is due today."))
}

func TestDeleteInTheForm(t *testing.T) {
	app, api := household(t, task("Buy filters"), task("Sort receipts"))
	s := open(t, app, api, "/todo?edit=buy")
	s.Press("button", "Delete")
	s.WaitFor("the message", has(s, "To-do deleted"))
	s.WaitFor("the drawer to close", closed(s))
	s.WaitFor("the to-do to go", lacks(s, "Buy filters"))
}

func TestAddAStep(t *testing.T) {
	app, api := household(t, task("Close the month"))
	s := open(t, app, api, "/todo?step=close")
	s.Fill("What needs doing", "Reconcile everything")
	s.Press("button", "Add step")
	s.WaitFor("the message", has(s, "Step added"))
	s.WaitFor("the count", has(s, "0 of 1 step is done"))
}

func TestGone(t *testing.T) {
	app, api := household(t, task("Buy filters"))
	s := open(t, app, api, "/todo?edit=nothing")
	s.WaitFor("the explanation", has(s, "This no longer exists"))
	s.WaitFor("a way out", func() bool { return strings.Contains(s.Text(), "Close") })
}
