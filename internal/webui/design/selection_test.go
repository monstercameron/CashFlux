// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// selecting is a list of two groups with a bar that notes what it is asked to do.
type selecting struct {
	*webuitest.Screen
	all       *rx.Signal[[]string]
	selection *design.Selection

	mu   sync.Mutex
	done []string
	fail error
}

func (s *selecting) run(name string) func([]string) error {
	return func(ids []string) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.done = append(s.done, name+" "+strings.Join(ids, ","))
		return s.fail
	}
}

func (s *selecting) ran() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.done, "; ")
}

func drawSelecting(t *testing.T) *selecting {
	t.Helper()
	s := &selecting{all: rx.NewEqual([]string{"Rent", "Insurance", "Filters", "Letter"}, slices.Equal[[]string])}
	s.Screen = draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		s.selection = design.NewSelection(ctx, s.all.Get)
		groups := func(t *rx.Track) []design.Group {
			all := s.all.Get(t)
			return []design.Group{{ID: "late", Title: "Late", Rows: tasks(all[:2]...)}, {ID: "next", Title: "Next", Rows: tasks(all[2:]...)}}
		}
		return h.Div(s.selection.Button(ctx),
			design.Rows(ctx, design.RowsOpts{Label: kit.Lit("To-do"), Groups: groups, Selection: s.selection}),
			design.SelectionBar(ctx, s.selection, []design.BulkAction{
				{ID: "done", Label: kit.Lit("Mark as done"), Run: s.run("done")},
				{ID: "move", Label: kit.Lit("Move to"), Choices: []design.BulkChoice{{ID: "today", Label: kit.Lit("Today"), Run: s.run("today")}}},
				{ID: "for", Label: kit.Lit("For"), Choices: []design.BulkChoice{{ID: "sam", Label: kit.Lit("Sam"), Run: s.run("sam")}}},
				{ID: "delete", Label: kit.Lit("Delete"), Run: s.run("delete")},
				{ID: "change", Label: kit.Lit("Change"), Open: func(ids []string) { _ = s.run("open")(ids) }},
			}))
	})
	return s
}

func (s *selecting) want(t *testing.T, ids ...string) {
	t.Helper()
	got := slices.Clone(s.selection.IDs(rx.Untracked()))
	slices.Sort(got)
	slices.Sort(ids)
	if !slices.Equal(got, ids) {
		t.Errorf("chosen are %v, want %v", got, ids)
	}
}

func TestSelectingAndRunning(t *testing.T) {
	s := drawSelecting(t)
	if strings.Contains(s.Text(), "selected") {
		t.Error("the bar is there before anybody selects")
	}
	s.Press("button", "Select")
	if !strings.Contains(s.Text(), "0 selected") || len(s.QueryAll("a")) > 0 {
		t.Errorf("selecting did not start: %q", s.Text())
	}
	if _, disabled := s.Find("button", "Mark as done").Attr("disabled"); !disabled {
		t.Error("an action is offered for nothing")
	}
	s.Press("checkbox", "Select Rent")
	s.Press("checkbox", "Select Filters")
	s.want(t, "Rent", "Filters")
	s.Press("button", "Mark as done")
	s.WaitFor("the end of selecting", func() bool { return !strings.Contains(s.Text(), "selected") })
	if got := s.ran(); got != "done Rent,Filters" {
		t.Errorf("it did %q", got)
	}
	s.WaitFor("the focus on Select", func() bool { return focused(s.Screen) == "Select" })
	s.want(t)
}

func TestFailureKeepsTheSelection(t *testing.T) {
	s := drawSelecting(t)
	s.fail = errors.New("The books are closed.")
	s.Press("button", "Select")
	s.Press("button", "Select all 4")
	for _, name := range []string{"Move to", "Today"} {
		s.pressStarting(t, name)
	}
	s.WaitFor("the message", func() bool { return strings.Contains(s.Text(), "The books are closed.") })
	s.want(t, "Rent", "Insurance", "Filters", "Letter")
}

// A drawer that asks for more needs the selection until its own button was pressed.
func TestAnActionThatAsksForMoreFirst(t *testing.T) {
	s := drawSelecting(t)
	s.Press("button", "Select")
	s.Press("checkbox", "Select Rent")
	s.pressStarting(t, "More")
	s.pressStarting(t, "Change")
	s.want(t, "Rent")
	if got := s.ran(); got != "open Rent" {
		t.Errorf("it did %q", got)
	}
	s.selection.End()
	s.Flush()
	s.want(t)
	if strings.Contains(s.Text(), "selected") {
		t.Error("the bar is still there")
	}
}

// pressStarting presses the button or menu entry whose text starts with name.
func (s *selecting) pressStarting(t *testing.T, name string) {
	t.Helper()
	for _, el := range s.QueryAll(`button, [role="menuitem"]`) {
		if strings.HasPrefix(el.Text(), name) {
			s.User.Click(el)
			s.Flush()
			return
		}
	}
	t.Fatalf("there is no %q", name)
}

func TestOtherActionsAreInAMenu(t *testing.T) {
	s := drawSelecting(t)
	s.Press("button", "Select")
	s.Press("checkbox", "Select Letter")
	for _, el := range s.QueryAll("button") {
		// The menus of the rows are called "More for Rent".
		if _, named := el.Attr("aria-label"); !named && strings.HasPrefix(el.Text(), "More") {
			s.User.Click(el)
		}
	}
	s.Flush()
	s.pressStarting(t, "Sam")
	s.WaitFor("the end of selecting", func() bool { return !strings.Contains(s.Text(), "selected") })
	if got := s.ran(); got != "sam Letter" {
		t.Errorf("it did %q", got)
	}
}

func TestSelectingAGroupAndARange(t *testing.T) {
	s := drawSelecting(t)
	s.Press("button", "Select")
	s.Press("checkbox", "Select Rent")
	late := s.Find("checkbox", "Select all in Late")
	if state, _ := late.Attr("aria-checked"); state != "mixed" {
		t.Errorf("a group with one of two chosen is %q", state)
	}
	s.User.Click(late)
	s.want(t, "Rent", "Insurance")
	s.User.Click(late)
	s.want(t)

	s.Press("checkbox", "Select Insurance")
	last := s.Find("checkbox", "Select Letter")
	last.DispatchEventData("pointerdown", testkit.EventData{ShiftKey: true})
	last.DispatchEventData("click", testkit.EventData{ShiftKey: true})
	s.Flush()
	s.want(t, "Insurance", "Filters", "Letter")
}

func TestSelectingWithTheKeyboard(t *testing.T) {
	s := drawSelecting(t)
	press := func(data testkit.EventData) {
		t.Helper()
		s.QueryAll("#" + s.FocusedID())[0].DispatchEventData("keydown", data)
		s.Flush()
	}
	s.User.Click(s.Find("link", "Insurance"))
	press(testkit.EventData{Key: " "})
	s.want(t, "Insurance")
	if got := focused(s.Screen); got != "Select Insurance" {
		t.Fatalf("the focus is on %q", got)
	}
	press(testkit.EventData{Key: "ArrowDown", ShiftKey: true}) // past the heading of the next group
	press(testkit.EventData{Key: "ArrowDown", ShiftKey: true})
	s.want(t, "Insurance", "Filters", "Letter")
	press(testkit.EventData{Key: "ArrowUp", ShiftKey: true})
	s.want(t, "Insurance", "Filters")
	s.DispatchDocumentEventData("keydown", testkit.EventData{Key: "Escape"})
	s.Flush()
	s.want(t)
	if got := focused(s.Screen); got != "Insurance" {
		t.Errorf("the focus is on %q", got)
	}
}

func TestSelectionFollowsTheRecords(t *testing.T) {
	s := drawSelecting(t)
	s.selection.Signal().Set([]string{"Rent", "Letter"}) // as a table does it
	s.Flush()
	if !strings.Contains(s.Text(), "2 selected") {
		t.Error("a box ticked in a table does not bring the bar")
	}
	s.all.Set([]string{"Insurance", "Filters", "Letter"})
	s.Flush()
	s.want(t, "Letter")
	s.selection.Signal().Set(nil)
	s.Flush()
	if strings.Contains(s.Text(), "selected") {
		t.Error("the bar stays when nothing is chosen in a table")
	}
}

// A page may have "Select" in its menu, which is gone as soon as it was chosen.
func TestSelectingFromAMenu(t *testing.T) {
	var selection *design.Selection
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		all := []string{"Rent", "Letter"}
		selection = design.NewSelection(ctx, rx.Const(all))
		return h.Div(design.Rows(ctx, design.RowsOpts{Label: kit.Lit("To-do"), Rows: rx.Const(tasks(all...)), Selection: selection}),
			design.SelectionBar(ctx, selection, nil))
	})
	selection.Start()
	s.Flush()
	s.Press("checkbox", "Select Letter")
	selection.End()
	s.WaitFor("the focus on the first record", func() bool { return focused(s) == "Rent" })
}

func TestSelectAllLabelShowsCountAndFallsBack(t *testing.T) {
	all := rx.NewEqual([]string{"Rent", "Insurance", "Filters"}, slices.Equal[[]string])
	var selection *design.Selection
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		selection = design.NewSelection(ctx, all.Get)
		return h.Div(design.SelectionBar(ctx, selection, nil))
	})
	selection.Start()
	s.Flush()
	if got := s.Find("button", "Select all 3"); got == nil || !got.Exists() {
		t.Fatalf("expected button %q, screen text: %q", "Select all 3", s.Text())
	}
	all.Set(nil)
	s.Flush()
	if got := s.Find("button", "Select all"); got == nil || !got.Exists() {
		t.Fatalf("expected fallback button %q when 0 selectable, screen text: %q", "Select all", s.Text())
	}
}
