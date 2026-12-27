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

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// pageMenu draws a menu of two groups. The page on the screen belongs to belongs.
func pageMenu(t *testing.T, belongs string) *webuitest.Screen {
	t.Helper()
	entry := func(id, name string) design.MenuItem {
		return design.MenuItem{NavItem: widgets.NavItem{ID: id, Label: kit.Lit(name), Href: "/" + id, Leading: design.IconHome.Draw}}
	}
	return draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.PageMenu(ctx, design.PageMenuOpts{Label: kit.Lit("Pages"), Column: true, Belongs: rx.Const(belongs), Groups: rx.Const([]design.MenuGroup{
			{ID: "plan", Label: kit.Lit("Plan"), Items: []design.MenuItem{entry("budgets", "Budgets"), entry("goals", "Goals")}},
			{ID: "setup", Label: kit.Lit("Set up"), Items: []design.MenuItem{entry("settings", "Settings"), entry("help", "Help")}},
		})})
	})
}

// inMenu are the entries that can be seen.
func inMenu(s *webuitest.Screen) string {
	var ids []string
	for _, line := range s.QueryAll(`[data-rail] li[data-shown="true"] [data-nav-item]`) {
		id, _ := line.Attr("data-nav-item")
		ids = append(ids, id)
	}
	return strings.Join(ids, " ")
}

func TestAGroupOfTheMenuFoldsButKeepsTheCurrentPage(t *testing.T) {
	s := pageMenu(t, "goals")
	s.Press("button", "Plan")
	if got := inMenu(s); got != "goals settings help" {
		t.Errorf("a closed group shows %q", got)
	}
	s.Press("button", "Set up")
	if got := inMenu(s); got != "goals" {
		t.Errorf("two closed groups show %q", got)
	}
	s.Press("button", "Plan")
	if got := inMenu(s); got != "budgets goals" {
		t.Errorf("an open group shows %q", got)
	}
}

// look types into the search, whose name is not on the screen.
func look(s *webuitest.Screen, text string) {
	field := s.Find("searchbox", "Find a page")
	s.User.Clear(field)
	s.User.Type(field, text)
	s.Flush()
}

func TestTheMenuFindsPagesInClosedGroupsToo(t *testing.T) {
	s := pageMenu(t, "")
	s.Press("button", "Set up")
	look(s, "  SET")
	if got := inMenu(s); got != "settings" {
		t.Errorf("a search shows %q", got)
	}
	if first := s.QueryAll(`li[data-first="true"] [data-nav-item="settings"]`); len(first) != 1 {
		t.Error("Enter does not say what it opens")
	}
	look(s, "yacht")
	if !strings.Contains(s.Text(), "No page is called “yacht”.") || inMenu(s) != "" {
		t.Errorf("without a page: %q", s.Text())
	}
	look(s, "")
	if got := inMenu(s); got != "budgets goals" {
		t.Errorf("after the search the menu shows %q", got)
	}
}

func TestANarrowMenuHasEverySignWithItsName(t *testing.T) {
	s := pageMenu(t, "")
	s.Press("button", "Plan")
	s.Press("button", "Collapse the menu")
	if got := inMenu(s); got != "settings help" {
		t.Errorf("a narrow menu shows %q", got)
	}
	s.Press("button", "Plan")
	if got := inMenu(s); got != "budgets goals settings help" {
		t.Errorf("a narrow menu with every group open shows %q", got)
	}
	if len(s.QueryAll("[data-rail] input")) > 0 || len(s.QueryAll(`[data-rail] [role="tooltip"]`)) != 4 {
		t.Error("a sign has no name, or the field is still there")
	}
	s.Press("button", "Find a page")
	if len(s.QueryAll("[data-rail] input")) != 1 {
		t.Error("a narrow menu does not open for a search")
	}
	s.Press("button", "Collapse the menu")
	s.Press("button", "Expand the menu")
	if got := inMenu(s); got != "budgets goals settings help" {
		t.Errorf("a menu that is wide again shows %q", got)
	}
}

func TestUnchangedGroupsDoNotRebuildMenuEntries(t *testing.T) {
	draws := 0
	makeGroups := func(customName, customHref string) []design.MenuGroup {
		lead := func(ctx context.Context) h.Node {
			draws++
			return design.IconHome.Draw(ctx)
		}
		return []design.MenuGroup{
			{ID: "plan", Label: kit.Lit("Plan"), Items: []design.MenuItem{
				{NavItem: widgets.NavItem{ID: "budgets", Label: kit.Lit("Budgets"), Href: "/budgets", Leading: lead}},
				{NavItem: widgets.NavItem{ID: "own-1", Label: kit.Lit(customName), Href: customHref, Leading: lead}},
			}},
		}
	}
	groups := rx.NewEqual(makeGroups("Shop", "/p/shop"), func(_, _ []design.MenuGroup) bool { return false })
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.PageMenu(ctx, design.PageMenuOpts{Label: kit.Lit("Pages"), Column: true, Groups: groups.Get})
	})
	firstDraws := draws
	if firstDraws == 0 {
		t.Fatal("entries were not drawn")
	}
	// Emitting an identical slice must not rebuild entries.
	groups.Set(makeGroups("Shop", "/p/shop"))
	s.Flush()
	if draws != firstDraws {
		t.Errorf("unchanged groups redrew entries: %d -> %d", firstDraws, draws)
	}
	// Renaming a custom page updates its label in place.
	groups.Set(makeGroups("Market", "/p/shop"))
	s.Flush()
	if !strings.Contains(s.Text(), "Market") || strings.Contains(s.Text(), "Shop") {
		t.Errorf("renamed entry did not update: %q", s.Text())
	}
	// Changing its address replaces only that entry.
	groups.Set(makeGroups("Market", "/p/market"))
	s.Flush()
	if len(s.QueryAll(`a[href="/p/market"]`)) != 1 {
		t.Errorf("updated href not present: %q", s.Text())
	}
}

// A household names its own groups and links. Another name shows at once, wherever the menu says it.
func TestARenamedGroupAndLinkOfTheMenuShowTheNewName(t *testing.T) {
	made := func(group, link string) []design.MenuGroup {
		return []design.MenuGroup{{ID: "own", Label: kit.Lit(group), Items: []design.MenuItem{
			{NavItem: widgets.NavItem{ID: "own.bank", Label: kit.Lit(link), Href: "https://bank.example", Leading: design.IconHome.Draw}},
		}}}
	}
	groups := rx.NewEqual(made("Trips", "Old bank"), func(_, _ []design.MenuGroup) bool { return false })
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.PageMenu(ctx, design.PageMenuOpts{Label: kit.Lit("Pages"), Column: true, Groups: groups.Get,
			More: func(string, string) []widgets.MenuEntry {
				return []widgets.MenuEntry{{ID: "hide", Label: kit.Lit("Hide")}}
			}})
	})
	groups.Set(made("Holidays", "New bank"))
	s.Flush()
	look := func(where string) {
		t.Helper()
		all := s.HTML()
		if !strings.Contains(s.Text(), "Holidays") || !strings.Contains(s.Text(), "New bank") {
			t.Errorf("%s: the new names are not in the menu: %s", where, s.Text())
		}
		for _, old := range []string{"Trips", "Old bank"} {
			if strings.Contains(all, old) {
				t.Errorf("%s: the menu still says %q", where, old)
			}
		}
	}
	look("the menu")
	s.QueryAll("[data-rail] li")[0].DispatchEventData("pointerenter", testkit.EventData{PointerType: "mouse"})
	s.Find("button", "More for New bank")
	look("with a mouse on the link")
}
