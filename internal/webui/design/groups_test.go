// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// groupedList is a list the test changes, with folding that works.
type groupedList struct {
	*webuitest.Screen
	groups *rx.Signal[[]design.Group]
}

func drawGroups(t *testing.T, groups ...design.Group) *groupedList {
	t.Helper()
	l := &groupedList{groups: rx.NewEqual(groups, func(_, _ []design.Group) bool { return false })}
	l.Screen = draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("To-do"), Groups: l.groups.Get, OnFold: func(id string, folded bool) {
			l.change(id, func(g *design.Group) { g.Folded = folded })
		}})
	})
	return l
}

func (l *groupedList) change(id string, edit func(*design.Group)) {
	groups := append([]design.Group(nil), l.groups.Peek()...)
	for i := range groups {
		if groups[i].ID == id {
			edit(&groups[i])
		}
	}
	l.groups.Set(groups)
	l.Flush()
}

// focused is the text or the name of the element with the focus.
func focused(s *webuitest.Screen) string {
	id := s.FocusedID()
	if id == "" || len(s.QueryAll("#"+id)) == 0 {
		return ""
	}
	el := s.QueryAll("#" + id)[0]
	if name, ok := el.Attr("aria-label"); ok {
		return name
	}
	return el.Text()
}

func tasks(titles ...string) []design.Row {
	rows := make([]design.Row, len(titles))
	for i, title := range titles {
		rows[i] = design.Row{ID: title, Title: title, Href: "?open=" + title, Tick: &design.Tick{Label: "Mark " + title + " as done"},
			Menu: []widgets.MenuEntry{{ID: "edit", Label: kit.Lit("Edit")}}}
	}
	return rows
}

func TestGroupHeading(t *testing.T) {
	pressed := false
	l := drawGroups(t, design.Group{ID: "cash", Title: "Cash", Note: "Two currencies", Count: 2, Rows: tasks("Checking"),
		Total:  &kernel.Total{Amount: money.New(1292918, "USD"), Missing: []string{"CHF"}},
		Action: &widgets.Action{ID: "all", Label: kit.Lit("Move all"), OnClick: func() { pressed = true }}})
	for _, want := range []string{"Cash 2", "Two currencies", "$12,929.18", "Without CHF, which has no exchange rate"} {
		if !strings.Contains(l.Text(), want) {
			t.Errorf("%q is missing from %q", want, l.Text())
		}
	}
	l.Press("button", "Move all")
	if !pressed {
		t.Error("the action does nothing")
	}
	l.change("cash", func(g *design.Group) { g.Count, g.Total, g.Action, g.Note = 0, nil, nil, "" })
	if text := l.Text(); !strings.HasPrefix(text, "CashChecking") {
		t.Errorf("parts that are gone are still there: %q", text)
	}
}

// The line for the time a sum covers and the one for a missing rate stand under each other.
func TestGroupHeadingWithTwoLines(t *testing.T) {
	l := drawGroups(t, design.Group{ID: "out", Title: "Spending", Note: "Last 12 months", Total: &kernel.Total{Amount: money.New(500, "USD"), Missing: []string{"CHF"}}})
	lines := func() []string {
		var out []string
		for _, el := range l.QueryAll(`[data-group="out"] [data-lines] span`) {
			out = append(out, el.Text())
		}
		return out
	}
	if got := lines(); len(got) != 2 || got[0] != "Last 12 months" || !strings.HasPrefix(got[1], "Without CHF") {
		t.Errorf("the lines are %q", got)
	}
	l.change("out", func(g *design.Group) { g.Note, g.Total = "This month", nil })
	if got := lines(); len(got) != 1 || got[0] != "This month" {
		t.Errorf("without a sum the lines are %q", got)
	}
}

// "Cash and savings" stands under "You own" and, for an overdrawn account, under "You owe". A screen reader
// lists both as regions, which had the same name.
func TestAGroupIsNamedAfterItsListToo(t *testing.T) {
	groups := rx.Const([]design.Group{{ID: "cash", Title: "Cash and savings", Rows: tasks("Checking")}})
	for title, want := range map[string]string{"You owe": "You owe Cash and savings", "": "Cash and savings"} {
		s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Accounts"), Title: kit.Lit(title), Groups: groups})
		})
		ids, _ := s.QueryAll(`[data-group="cash"]`)[0].Attr("aria-labelledby")
		var words []string
		for _, id := range strings.Fields(ids) {
			words = append(words, s.QueryAll("#" + id)[0].Text())
		}
		if got := strings.Join(words, " "); got != want {
			t.Errorf("under %q the group is called %q, want %q", title, got, want)
		}
	}
}

func TestGroupsFold(t *testing.T) {
	l := drawGroups(t, design.Group{ID: "late", Title: "Late", Rows: tasks("Rent")}, design.Group{ID: "done", Title: "Done", Folded: true, Rows: tasks("Filters")})
	if strings.Contains(l.Text(), "Filters") {
		t.Error("a folded group shows its rows")
	}
	l.Press("button", "Done")
	l.Find("link", "Filters")
	head := l.Find("button", "Done")
	if open, _ := head.Attr("aria-expanded"); open != "true" {
		t.Error("the heading does not say that it is open")
	}
	l.User.Press(head, "ArrowLeft")
	if strings.Contains(l.Text(), "Filters") {
		t.Error("the left arrow does not fold")
	}
	l.User.Press(head, "ArrowRight")
	l.Find("link", "Filters")
}

func TestArrowKeysWalkThroughTheList(t *testing.T) {
	l := drawGroups(t, design.Group{ID: "late", Title: "Late", Rows: tasks("Rent", "Insurance")}, design.Group{ID: "done", Title: "Done", Folded: true, Rows: tasks("Filters")})
	at := l.Find("link", "Rent")
	l.User.Click(at)
	for _, step := range []struct{ key, want string }{
		{"ArrowDown", "Insurance"}, {"ArrowDown", "Done"}, {"ArrowDown", "Done"}, {"Home", "Late"}, {"ArrowUp", "Late"}, {"End", "Done"}, {"ArrowUp", "Insurance"},
	} {
		at.DispatchEventData("keydown", testkit.EventData{Key: step.key})
		l.Flush()
		if got := focused(l.Screen); got != step.want {
			t.Fatalf("%s goes to %q, want %q", step.key, got, step.want)
		}
		at = l.QueryAll("#" + l.FocusedID())[0]
	}
}

func TestFocusAfterARowGoesAway(t *testing.T) {
	l := drawGroups(t, design.Group{ID: "late", Title: "Late", Rows: tasks("Rent", "Insurance", "Filters")})
	take := func(label string) { l.User.Click(l.Find("checkbox", label)) }
	rows := func(want string, titles ...string) {
		t.Helper()
		l.change("late", func(g *design.Group) { g.Rows = tasks(titles...) })
		if got := focused(l.Screen); got != want {
			t.Errorf("the focus is on %q, want %q", got, want)
		}
	}
	take("Mark Insurance as done")
	rows("Mark Filters as done", "Rent", "Filters")
	take("Mark Filters as done")
	rows("Mark Rent as done", "Rent")
	take("Mark Rent as done")
	rows("Late")
}

// Moving a row up or down puts the browser's focus nowhere, so the list gives it back.
func TestFocusFollowsARowThatMoves(t *testing.T) {
	l := drawGroups(t, design.Group{ID: "late", Title: "Late", Rows: tasks("Rent", "Insurance")})
	l.Press("button", "More for Insurance")
	l.Press("menuitem", "Edit")
	l.change("late", func(g *design.Group) { g.Rows = tasks("Insurance", "Rent") })
	if got := focused(l.Screen); got != "More for Insurance" {
		t.Errorf("the focus is on %q", got)
	}
}

// A payment that gets its category leaves the ones that need one. When its new place is out of sight the focus goes
// to the next row, because the page scrolled by a thousand pixels after it, away from the ones still to do.
func TestFocusDoesNotFollowARowOutOfSight(t *testing.T) {
	window := observers.NewMocks()
	window.SetViewportSize(observers.SizeEntry{Width: 1280, Height: 900}) // where nothing here is: it has no size
	rows := rx.NewEqual(tasks("Coffee", "Parking", "Rent"), nil)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Rows(observers.WithMocks(ctx, window), design.RowsOpts{Label: kit.Lit("Payments"), Rows: rows.Get})
	})
	s.Press("button", "More for Coffee")
	s.Press("menuitem", "Edit")
	rows.Set(tasks("Parking", "Rent", "Coffee"))
	s.Flush()
	if got := focused(s); got != "More for Parking" {
		t.Errorf("the focus is on %q, want the row that took the place", got)
	}
}

// A row that changes while its menu is open, as after a sync, is drawn anew when the menu closes, and the
// button that opened the menu is a new one then.
func TestFocusStaysOnTheMenuOfARowThatChangedWhileItWasOpen(t *testing.T) {
	row := design.Row{ID: "rent", Title: "Rent", Menu: []widgets.MenuEntry{{ID: "pay", Label: kit.Lit("Pay")}}}
	s, rows, _ := drawRows(t, "/t", row)
	s.Press("button", "More for Rent")
	row.Note = "Paid"
	rows.Set([]design.Row{row})
	s.Flush()
	if strings.Contains(s.Text(), "Paid") {
		t.Fatal("the row was drawn anew under its open menu")
	}
	s.User.Press(s.Find("menuitem", "Pay"), "Escape")
	s.Flush()
	if !strings.Contains(s.Text(), "Paid") {
		t.Fatalf("the row was not drawn anew: %q", s.Text())
	}
	if got := focused(s); got != "More for Rent" {
		t.Errorf("the focus is on %q", got)
	}
}

// A group that never folds has a heading and no button, although its rows fold.
func TestAFixedGroupHasNoArrow(t *testing.T) {
	below := tasks("Mortgage")
	house := design.Row{ID: "house", Title: "Housing", FoldLabel: "What is in Housing", Rows: below}
	l := drawGroups(t, design.Group{ID: "spending", Title: "Spending", Fixed: true, Folded: true, Rows: []design.Row{house}})
	if got := len(l.QueryAll(`[data-control="fold"][aria-expanded]`)); got != 1 {
		t.Errorf("%d things fold, not only the row", got)
	}
	if text := l.Text(); !strings.Contains(text, "Spending") || !strings.Contains(text, "Mortgage") {
		t.Errorf("the group is folded: %s", text)
	}
}
