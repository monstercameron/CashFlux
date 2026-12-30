// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package todo_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/prefs"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/todo"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// today is the household's day in every test, a Wednesday.
var today = time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)

type option func(*domain.Task)

func due(days int) option { return func(t *domain.Task) { t.Due = today.AddDate(0, 0, days) } }

func done(t *domain.Task) { t.Status = domain.StatusDone }

func important(t *domain.Task) { t.Priority = tasks.High }

func every(r tasks.Repeat) option { return func(t *domain.Task) { t.Recurrence = r } }

func of(member string) option { return func(t *domain.Task) { t.MemberID = member } }

func task(title string, options ...option) domain.Task {
	id := strings.ToLower(strings.Fields(title)[0])
	out := domain.Task{ID: id, Title: title, Status: domain.StatusOpen, Priority: tasks.Medium}
	for _, set := range options {
		set(&out)
	}
	return out
}

// household has two members, a checking account and these to-dos.
func household(t *testing.T, list ...domain.Task) (*webuitest.App, tasks.API) {
	t.Helper()
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: "checking", Name: "Everyday checking", Currency: "USD"})
	kerneltest.Seed(t, app.Fixture, kernel.Tasks, list...)
	return app, tasks.New(app.Kernel)
}

func open(t *testing.T, app *webuitest.App, api tasks.API, address string) *webuitest.Screen {
	t.Helper()
	return app.Open(t, "/todo", address, page.Page(api), page.Copy)
}

func has(s *webuitest.Screen, text string) func() bool {
	return func() bool { return strings.Contains(s.Text(), text) }
}

func lacks(s *webuitest.Screen, text string) func() bool {
	return func() bool { return !strings.Contains(s.Text(), text) }
}

func closed(s *webuitest.Screen) func() bool {
	return func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 }
}

// choose picks an entry of a row's menu.
func choose(s *webuitest.Screen, title, entry string) {
	s.Press("button", "More for "+title)
	s.Press("menuitem", entry)
}

func TestAnswer(t *testing.T) {
	for _, tc := range []struct {
		name string
		list []domain.Task
		want string
	}{
		{"several late, one today", []domain.Task{task("Cancel the gym trial", due(-3)), task("Chase the refund", due(-2)), task("Pay the bill", due(0))}, "2 to-dos are late. The oldest is Cancel the gym trial, due Mar 15. 1 more is due today."},
		{"one late", []domain.Task{task("Cancel the gym trial", due(-5)), task("Pay the bill", due(1))}, "1 to-do is late. Cancel the gym trial was due Mar 13."},
		{"several today", []domain.Task{task("Pay the bill", due(0)), task("Call the bank", due(0))}, "2 to-dos are due today. Nothing is late."},
		{"one today", []domain.Task{task("Pay the bill", due(0))}, "1 to-do is due today. Nothing is late."},
		{"one later", []domain.Task{task("Pay the bill", due(2)), task("Sort receipts")}, "Nothing is due today. Next is Pay the bill, due Friday."},
		{"no days", []domain.Task{task("Sort receipts"), task("Buy filters")}, "2 to-dos are open. None of them has a day."},
		{"one without a day", []domain.Task{task("Sort receipts")}, "1 to-do is open. It has no day."},
		{"all done", []domain.Task{task("Sort receipts", done)}, "Everything on the list is done."},
		{"nothing", nil, "Keep your money chores in one place"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, api := household(t, tc.list...)
			s := open(t, app, api, "/todo")
			s.WaitFor("the answer", has(s, tc.want))
			if s.Title() != "To-do" {
				t.Errorf("title %q", s.Title())
			}
		})
	}
}

func TestGroupsAndFacts(t *testing.T) {
	app, api := household(t,
		task("Cancel the gym trial", due(-5), of("ana")),
		task("Pay the bill", due(0), important, every(tasks.Monthly)),
		task("Close the month", due(12)),
		task("Reconcile everything", due(1), func(t *domain.Task) { t.ParentID = "close" }),
		task("Update the balance", func(t *domain.Task) { t.RelatedType, t.RelatedID = tasks.ToAccount, "checking" }),
		task("Buy filters", done))
	s := open(t, app, api, "/todo")
	for _, want := range []string{"Late 1", "Was due Mar 13", "For Ana", "Today 1", "Important", "Every month", "Next 7 days 1", "Due tomorrow", "Step of Close the month",
		"Later 1", "0 of 1 step is done", "No day 1", "About Everyday checking", "Done 1"} {
		s.WaitFor(want, has(s, want))
	}
	if strings.Contains(s.Text(), "Due today") || strings.Contains(s.Text(), "Buy filters") {
		t.Errorf("the page says too much:\n%s", s.Text())
	}
	s.Press("button", "Done 1")
	s.WaitFor("the finished one", has(s, "Buy filters"))
	s.Press("button", "Late 1")
	s.WaitFor("the group to fold", lacks(s, "For Ana"))
}

func TestALongPileIsShortened(t *testing.T) {
	list := []domain.Task{task("Water the plants", due(0))}
	for i := range 60 {
		list = append(list, task(fmt.Sprintf("Chore%02d of a long winter", i), due(-60+i)))
	}
	app, api := household(t, list...)
	s := open(t, app, api, "/todo")
	s.WaitFor("the first ones and what is due today", func() bool { return has(s, "Chore09")() && has(s, "Water the plants")() })
	if strings.Contains(s.Text(), "Chore10") {
		t.Error("the list shows all late ones at once")
	}
	s.Press("button", "Show 50 more")
	s.WaitFor("the others", has(s, "Chore59"))
	s.Press("button", "Move all to today")
	s.WaitFor("all of them to move", has(s, "61 to-dos are due today. Nothing is late."))
	s.Press("button", "Undo")
	s.WaitFor("all of them to return", has(s, "60 to-dos are late."))
}

func TestTickAndUndo(t *testing.T) {
	app, api := household(t, task("Pay the bill", due(0), every(tasks.Weekly)), task("Buy filters"))
	s := open(t, app, api, "/todo?done=1")
	s.Press("checkbox", "Mark Buy filters as done")
	s.WaitFor("the message", has(s, "To-do done"))
	s.Press("checkbox", "Reopen Buy filters")
	s.WaitFor("the message", has(s, "To-do reopened"))
	s.Press("checkbox", "Mark Pay the bill as done")
	s.WaitFor("the next one", has(s, "To-do done. The next one is due Mar 25."))
	s.WaitFor("the answer to follow", has(s, "Next is Pay the bill, due Mar 25."))
	s.Press("button", "Undo")
	s.WaitFor("the to-do to return", has(s, "1 to-do is due today."))
}

func TestMoveToAnotherDay(t *testing.T) {
	app, api := household(t, task("Cancel the trial", due(-5)), task("Chase the refund", due(-2)))
	s := open(t, app, api, "/todo")
	choose(s, "Cancel the trial", "Tomorrow")
	s.WaitFor("the message", has(s, "To-do moved"))
	s.WaitFor("the answer", has(s, "1 to-do is late. Chase the refund"))
	s.Press("button", "Undo")
	s.WaitFor("both to be late", has(s, "2 to-dos are late."))
	s.WaitFor("the message", has(s, "Undone")) // or it could take the place of the next one
	s.Press("button", "Move all to today")
	s.WaitFor("the pile to go", has(s, "2 to-dos are due today. Nothing is late."))
	s.WaitFor("the message", has(s, "2 to-dos moved"))
}

func TestOtherArrangements(t *testing.T) {
	app, api := household(t, task("Alpha", due(0)), task("Beta"), task("Gamma"))
	s := open(t, app, api, "/todo?by=priority")
	s.WaitFor("the groups", has(s, "Normal 3"))
	s.WaitFor("the day", has(s, "Due today"))
	s.Press("button", "More for Beta")
	s.Press("menuitemradio", "Important")
	s.WaitFor("the new group", has(s, "Important 1"))
	s.WaitFor("the message", has(s, "Priority changed"))

	s = open(t, app, api, "/todo?by=mine")
	s.WaitFor("one group", has(s, "Open 3"))
	choose(s, "Gamma", "Move to top")
	s.WaitFor("the message", has(s, "Order changed"))
	s.WaitFor("the new order", has(s, "Open 3GammaAlpha"))
}

func TestDelete(t *testing.T) {
	app, api := household(t, task("Close the month"), task("Reconcile", func(t *domain.Task) { t.ParentID = "close" }))
	s := open(t, app, api, "/todo")
	choose(s, "Close the month", "Delete")
	s.WaitFor("the message", has(s, "2 to-dos deleted, steps included"))
	s.Press("button", "Undo")
	s.WaitFor("the to-do to return", has(s, "0 of 1 step is done"))
}

func TestNothingMatches(t *testing.T) {
	app, api := household(t, task("Buy filters"))
	s := open(t, app, api, "/todo?q=insurance&priority=high")
	s.WaitFor("the explanation", has(s, "No to-do matches"))
	if said := s.QueryAll(`[role="status"][aria-live="polite"]`); !slices.ContainsFunc(said, func(el *testkit.TestEl) bool { return strings.Contains(el.Text(), "No to-do matches") }) {
		t.Error("a screen reader is not told that nothing matches")
	}
	s.Press("button", "Clear filters")
	s.WaitFor("the list", has(s, "Buy filters"))
}

func TestViewersOnlyLook(t *testing.T) {
	app, api := household(t, task("Update the balance", due(-1), func(t *domain.Task) { t.RelatedType, t.RelatedID = tasks.ToAccount, "checking" }),
		task("Buy filters", due(-1)))
	app.Identity.Become(domain.RoleViewer)
	s := open(t, app, api, "/todo")
	s.WaitFor("the note", has(s, "You can look at this page, but not change it."))
	if boxes := s.QueryAll(`input[type="checkbox"]`); len(boxes) > 0 {
		t.Errorf("a viewer is offered %d ticks", len(boxes))
	}
	for _, name := range []string{"Move all to today", "More for Buy filters"} {
		if strings.Contains(s.Text(), name) {
			t.Errorf("a viewer is offered %q", name)
		}
	}
	s.Press("button", "More for Update the balance")
	s.Find("menuitem", "Go to Everyday checking")
	if entries := s.QueryAll("menuitem"); len(entries) != 1 {
		t.Errorf("a viewer is offered %d entries, want the link alone", len(entries))
	}
}

func TestCalendarSaturdayWeekStartAndEdgeDays(t *testing.T) {
	// Today is March 18, 2026. Add one March task and one April 2 task (in March's 6-week grid).
	app, api := household(t,
		task("March chore", due(0)),
		task("April chore", func(t *domain.Task) { t.Due = time.Date(2026, time.April, 2, 0, 0, 0, 0, time.UTC) }),
	)
	raw, err := json.Marshal(prefs.Prefs{WeekStart: prefs.WeekSaturday})
	if err != nil {
		t.Fatal(err)
	}
	app.Store.Write(t, kernel.SettingValues.Table(), prefs.StorageKey, string(raw))

	s := open(t, app, api, "/todo?view=calendar")
	s.WaitFor("saturday calendar", func() bool { return len(s.QueryAll("th")) > 0 && strings.Contains(s.Text(), "March chore") })
	firstHead := strings.TrimSpace(s.QueryAll("th")[0].Text())
	if !strings.HasPrefix(firstHead, "Sa") {
		t.Errorf("todo calendar first header = %q, want Saturday", firstHead)
	}
	// Edge day April 2 has a badge / accessible count on March's calendar, while the month agenda
	// beside it shows only March tasks.
	apr2 := s.QueryAll(`td[data-date="2026-04-02"]`)
	if len(apr2) != 1 {
		t.Fatalf("expected 1 cell for 2026-04-02 on March calendar, got %d", len(apr2))
	}
	if label, _ := apr2[0].Attr("aria-label"); !strings.Contains(label, "1 to-do") {
		t.Errorf("April 2 edge cell label = %q, want 1 to-do", label)
	}
	if strings.Contains(s.Text(), "April chore") {
		t.Errorf("March agenda leaked edge-day task April chore:\n%s", s.Text())
	}
}
