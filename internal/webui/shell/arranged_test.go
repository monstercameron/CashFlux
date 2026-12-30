// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package shell_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/menu"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/shell"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// withMenu opens the shell with the drawer of all pages.
func withMenu(t *testing.T) (*webuitest.Screen, menu.API, settings.API) {
	t.Helper()
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Members, ana)
	look, area := settings.NewWithHost(app.Kernel, device{}), menu.New(app.Kernel)
	layout := shell.Frame(shell.Areas{Household: household.New(app.Kernel, new(household.Memory), app.Tell), Pages: pages.New(app.Kernel), Settings: look, Menu: area})
	s := app.Open(t, "/{page...}", "/budgets", func(ctx context.Context, rc *router.Context) h.Node {
		return layout(ctx, rc, h.Main(h.H1(h.T("A page"))))
	}, shell.Copy)
	s.Press("button", "All pages")
	s.WaitFor("the menu", func() bool { return strings.Contains(inRail(s), "budgets") })
	return s, area, look
}

// inRail are the entries of the menu, by their IDs.
func inRail(s *webuitest.Screen) string {
	var ids []string
	for _, line := range s.QueryAll(`[data-rail] [data-nav-item]`) {
		id, _ := line.Attr("data-nav-item")
		ids = append(ids, id)
	}
	return strings.Join(ids, " ")
}

func TestTheMenuIsAsAMemberArrangedIt(t *testing.T) {
	s, area, look := withMenu(t)
	ok := func(_ kernel.Receipt, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ok(area.Hide(t.Context(), menu.Place{Group: "understand"}, true))
	ok(area.Hide(t.Context(), menu.Place{Group: "organize"}, true))
	ok(area.Hide(t.Context(), menu.Place{Group: "setup"}, true))
	ok(area.Hide(t.Context(), menu.Place{Group: "daily"}, true))
	ok(area.Hide(t.Context(), menu.Place{Group: "plan", Entry: "debt"}, true))
	ok(area.Favourite(t.Context(), menu.Place{Group: "plan", Entry: "goals"}, true))
	ok(area.AddGroup(t.Context(), menu.Draft{ID: "g", Name: "Friday", Entries: []menu.DraftEntry{{ID: "budgets"}, {ID: "x", Name: "My bank", Address: "bank.example"}}}))
	want := "plan.goals g.budgets g.x budgets goals allocate plan planning events"
	s.WaitFor("the menu as it was arranged", func() bool { return inRail(s) == want })
	if link := s.QueryAll(`[data-nav-item="g.x"]`)[0]; !hasAttr(link, "href", "https://bank.example") || !hasAttr(link, "rel", "noopener noreferrer") || !hasAttr(link, "target", "_blank") {
		t.Error("another site opens in place of the app")
	}
	// What the household left out nobody can bring back for themselves.
	ok(look.SetPageHidden(t.Context(), "goals", true))
	s.WaitFor("a page of the household to go", func() bool { return inRail(s) == "g.budgets g.x budgets allocate plan planning events" })
	ok(area.Reset(t.Context()))
	s.WaitFor("the whole menu", func() bool {
		return strings.HasPrefix(inRail(s), "dashboard transactions") && !strings.Contains(inRail(s), "goals")
	})
}

func hasAttr(el interface{ Attr(string) (string, bool) }, name, want string) bool {
	got, _ := el.Attr(name)
	return got == want
}

func TestTheDrawerArrangesTheMenu(t *testing.T) {
	s, area, _ := withMenu(t)
	s.Press("button", "Customize")
	s.WaitFor("the drawer", has(s, "This is only your menu."))
	s.Press("switch", "Show Plan in the menu")
	s.WaitFor("a group to go", func() bool { return !strings.Contains(inRail(s), "allocate") })
	s.Press("button", "Show everything")
	s.WaitFor("it to come back", func() bool { m, err := area.Menu(t.Context()); return err == nil && m.Hidden == 0 })
	s.Press("button", "New group")
	s.WaitFor("the form", has(s, "Links of your own"))
	s.WaitFor("the caret in the name", focusOn(s, "Name"))
	s.Press("button", "Cancel")
	s.WaitFor("the list", has(s, "This is only your menu."))
	s.WaitFor("the focus on the button of before", focusOn(s, "New group"))
}

// focusOn reports whether the keyboard is on the field or the button of this name.
func focusOn(s *webuitest.Screen, name string) func() bool {
	return func() bool {
		id := s.FocusedID()
		if id == "" {
			return false
		}
		for _, el := range s.QueryAll("button, input") {
			if got, _ := el.Attr("id"); got != id {
				continue
			}
			says, _ := el.Attr("aria-label")
			for _, label := range s.QueryAll("label") {
				if of, _ := label.Attr("for"); of == id {
					says += label.Text()
				}
			}
			return strings.Contains(says+el.Text(), name)
		}
		return false
	}
}

func TestAltShortcutsJumpAndMoveFavourites(t *testing.T) {
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Members, ana)
	look, area := settings.NewWithHost(app.Kernel, device{}), menu.New(app.Kernel)
	layout := shell.Frame(shell.Areas{Household: household.New(app.Kernel, new(household.Memory), app.Tell), Pages: pages.New(app.Kernel), Settings: look, Menu: area})
	s := app.Open(t, "/{page...}", "/budgets", func(ctx context.Context, rc *router.Context) h.Node {
		return layout(ctx, rc, h.Main(h.H1(h.Text(func(t *rx.Track) string { return "At " + rc.Location(t).Path }))))
	}, shell.Copy)
	ok := func(_ kernel.Receipt, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// Without favourites, Alt+2 jumps to the second visible page (Transactions).
	s.WaitFor("initial page", has(s, "At /budgets"))
	s.DispatchDocumentEventData("keydown", testkit.EventData{Code: "Digit2", Key: "2", AltKey: true})
	s.WaitFor("second visible page", has(s, "At /transactions"))
	// While typing in a field or holding Ctrl/Shift/Meta, Alt+1 does nothing.
	s.DispatchDocumentEventData("keydown", testkit.EventData{Code: "Digit1", Key: "1", AltKey: true, TargetEditable: true})
	s.Flush()
	if !has(s, "At /transactions")() {
		t.Error("Alt+1 fired inside an editable target")
	}
	s.DispatchDocumentEventData("keydown", testkit.EventData{Code: "Digit1", Key: "1", AltKey: true, CtrlKey: true})
	s.Flush()
	if !has(s, "At /transactions")() {
		t.Error("Ctrl+Alt+1 jumped")
	}
	// With favourites, Alt+1..9 jumps through favourites in order, and Alt+ArrowUp/Down reorders them.
	ok(area.Favourite(t.Context(), menu.Place{Group: "plan", Entry: "budgets"}, true))
	ok(area.Favourite(t.Context(), menu.Place{Group: "plan", Entry: "goals"}, true))
	s.Press("button", "All pages")
	s.WaitFor("favourites in rail", func() bool { return strings.HasPrefix(inRail(s), "plan.budgets plan.goals") })
	goalsLink := s.QueryAll(`[data-rail] [data-nav-item="plan.goals"]`)[0]
	if prevented := goalsLink.DispatchEventData("keydown", testkit.EventData{Key: "ArrowUp", AltKey: true}); !prevented {
		t.Error("Alt+ArrowUp on movable favourite did not prevent default")
	}
	s.WaitFor("goals moved above budgets", func() bool { return strings.HasPrefix(inRail(s), "plan.goals plan.budgets") })
	nonFav := s.QueryAll(`[data-rail] [data-nav-item="transactions"]`)[0]
	if prevented := nonFav.DispatchEventData("keydown", testkit.EventData{Key: "ArrowUp", AltKey: true}); prevented {
		t.Error("Alt+ArrowUp on non-favourite prevented default")
	}
	// Pressing Escape on a focused link inside the drawer closes it, then Alt+1 goes to Goals.
	goalsLink = s.QueryAll(`[data-rail] [data-nav-item="plan.goals"]`)[0]
	goalsLink.KeyDown("Escape")
	s.WaitFor("drawer closed", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 })
	s.DispatchDocumentEventData("keydown", testkit.EventData{Code: "Digit1", Key: "¡", AltKey: true})
	s.WaitFor("first favourite after reorder", has(s, "At /goals"))
}
