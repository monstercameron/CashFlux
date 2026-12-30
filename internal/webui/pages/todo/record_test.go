// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package todo_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func step(of string) option { return func(t *domain.Task) { t.ParentID = of } }

// line types into a field for quickly adding.
func line(s *webuitest.Screen, field, text string) { s.User.Type(s.Find("textbox", field), text) }

func TestQuickAdd(t *testing.T) {
	app, api := household(t, task("Buy filters"))
	s := open(t, app, api, "/todo")
	line(s, "Add a to-do", "Call the insurer Friday")
	s.WaitFor("what it understood", has(s, "Adds “Call the insurer”, due Friday."))
	s.Press("button", "Add")
	s.WaitFor("the message", has(s, "To-do added"))
	s.WaitFor("the to-do", has(s, "Next 7 days 1Call the insurerDue Friday"))
	if got := s.Find("textbox", "Add a to-do").Value(); got != "" {
		t.Errorf("the field still says %q", got)
	}
	line(s, "Add a to-do", "Watch Black Friday")
	s.Press("button", "Keep my words")
	s.WaitFor("the words as typed", has(s, "Watch Black Friday"))
	line(s, "Add a to-do", "Pay the rent every month Friday")
	s.WaitFor("the repeat", has(s, "every month."))
	s.Press("button", "More details")
	s.WaitFor("the form", func() bool { return len(s.QueryAll(`[role="dialog"]`)) > 0 })
	if got := s.Field("What needs doing").Value(); got != "Pay the rent" {
		t.Errorf("the form starts with %q", got)
	}
	if got := s.Field("Day").Value(); got != "2026-03-20" {
		t.Errorf("the form starts on %q", got)
	}
	// The line is saved nowhere yet. Nobody answers the question here, so the form stays.
	s.User.Press(s.Field("What needs doing"), "Escape")
	s.Flush()
	if closed(s)() {
		t.Error("Escape closed the form and lost the line")
	}
}

func TestQuickAddEmptyShowsMessage(t *testing.T) {
	app, api := household(t, task("Buy filters"))
	s := open(t, app, api, "/todo")
	s.Press("button", "Add")
	s.WaitFor("empty validation message", has(s, "Type what needs doing first."))
}

func TestAddForTheChosenDay(t *testing.T) {
	app, api := household(t, task("Buy filters"))
	s := open(t, app, api, "/todo?view=calendar&day=2026-03-27")
	line(s, "Add for Mar 27", "Renew the pass")
	s.Press("button", "Add")
	s.WaitFor("the to-do", has(s, "Due Mar 27 1Show the whole monthRenew the pass"))
}

func TestSelecting(t *testing.T) {
	app, api := household(t, task("Alpha", due(-3)), task("Beta", due(-2)), task("Gamma"))
	s := open(t, app, api, "/todo")
	s.Press("button", "Select")
	s.Press("checkbox", "Select Alpha")
	s.Press("checkbox", "Select Gamma")
	s.WaitFor("the number", has(s, "2 selected"))
	s.Press("button", "Mark as done")
	s.WaitFor("the message", has(s, "2 to-dos done"))
	s.WaitFor("selecting to end", lacks(s, "selected"))
	s.Press("button", "Undo")
	s.WaitFor("them to return", has(s, "Late 2"))

	s.Press("button", "Select")
	s.Press("button", "Select all 3")
	s.WaitFor("the number", has(s, "3 selected"))
	for _, menu := range s.QueryAll("[data-menu]") {
		if strings.HasPrefix(menu.Text(), "More") {
			s.User.Click(menu)
		}
	}
	s.Press("menuitem", "Ana")
	s.WaitFor("the message", has(s, "3 to-dos handed over"))
	s.WaitFor("the member", has(s, "For Ana"))
}

func TestRecord(t *testing.T) {
	app, api := household(t,
		task("Close the month", due(12), important, every(tasks.Monthly), of("ana"), func(t *domain.Task) {
			t.Notes, t.ReminderLeadDays, t.RelatedType, t.RelatedID = "Statements are in\nthe blue folder.", 3, tasks.ToAccount, "checking"
		}),
		task("Reconcile everything", step("close")), task("Review payments", step("close"), done))
	s := open(t, app, api, "/todo?open=close")
	for _, want := range []string{"It is due Mar 30. 1 of 2 steps are done.", "RepeatsEvery month", "Reminder3 days before", "ForAna", "PriorityImportant",
		"AboutEveryday checking", "the blue folder.", "Reconcile everything"} {
		s.WaitFor(want, has(s, want))
	}
	line(s, "Add a step", "Read the report")
	s.QueryAll(`[role="dialog"] form button[type="submit"]`)[0].Click()
	s.WaitFor("the message", has(s, "Step added"))
	s.WaitFor("the step", has(s, "1 of 3 steps are done."))
	s.Press("button", "Mark as done")
	s.WaitFor("the answer", has(s, "This is done."))
	s.Press("button", "Reopen")
	s.WaitFor("the answer", has(s, "It is due Mar 30."))
	s.Press("button", "Edit")
	if got := s.Field("What needs doing").Value(); got != "Close the month" {
		t.Errorf("the form has %q", got)
	}
}

func TestRecordOfAStep(t *testing.T) {
	app, api := household(t, task("Close the month"), task("Reconcile everything", step("close")))
	s := open(t, app, api, "/todo?open=reconcile")
	s.WaitFor("the parent", has(s, "Step ofClose the month"))
	if _, err := api.Remove(t.Context(), "reconcile"); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("the news", has(s, "This no longer exists"))
}

// Old data has two to-dos that are steps of each other. Both are on the list, and a person can take them apart.
func TestTakingACircleApart(t *testing.T) {
	app, api := household(t, task("Hen", step("egg")), task("Egg", step("hen")), task("Plain"))
	s := open(t, app, api, "/todo?open=hen")
	s.WaitFor("what it is a step of", has(s, "Step ofEgg"))
	more := func() {
		for _, menu := range s.QueryAll(`[role="dialog"] [data-menu]`) {
			s.User.Click(menu)
		}
	}
	more()
	s.Press("menuitem", "Make it a to-do of its own")
	s.WaitFor("the message", has(s, "It is a to-do of its own now"))
	s.WaitFor("it to be on its own", lacks(s, "Step ofEgg"))
	s.Press("button", "Undo")
	s.WaitFor("the circle to be back", has(s, "Step ofEgg"))

	s = open(t, app, api, "/todo?open=plain")
	s.WaitFor("the answer", has(s, "It has no day."))
	more()
	if strings.Contains(s.Text(), "Make it a to-do of its own") {
		t.Error("one that is no step is offered to be one no more")
	}
}

func TestViewersReadTheRecord(t *testing.T) {
	app, api := household(t, task("Buy filters"))
	app.Identity.Become(domain.RoleViewer)
	s := open(t, app, api, "/todo?open=buy")
	s.WaitFor("the answer", has(s, "It has no day."))
	for _, word := range []string{"Mark as done", "Edit", "Steps", "Select"} {
		if strings.Contains(s.Text(), word) {
			t.Errorf("a viewer is offered %q", word)
		}
	}
}

func TestChecklist(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/todo")
	s.Press("button", "Add a checklist")
	s.WaitFor("the lists", has(s, "steps, done by"))
	s.WaitFor("their steps", has(s, "Reconcile each cash account to its statement"))
	s.Press("button", "Add checklist")
	s.WaitFor("the message", has(s, "Checklist added with 5 steps"))
	s.WaitFor("the drawer to close", closed(s))
	s.WaitFor("the to-do", has(s, "0 of 5 steps done"))
	s.Press("button", "Undo")
	s.WaitFor("the empty page", has(s, "Keep your money chores in one place"))
}
