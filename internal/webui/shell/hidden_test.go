// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package shell_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/shell"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

type device struct{ settings.Host }

// at opens an address inside the shell of a household that can choose its look.
func at(t *testing.T, address string) (*webuitest.Screen, settings.API) {
	t.Helper()
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Members, ana)
	area := settings.NewWithHost(app.Kernel, device{})
	layout := shell.Frame(shell.Areas{Household: household.New(app.Kernel, new(household.Memory), app.Tell), Pages: pages.New(app.Kernel), Settings: area})
	return app.Open(t, "/{page...}", address, func(ctx context.Context, rc *router.Context) h.Node {
		return layout(ctx, rc, h.Main(h.H1(h.T("A page"))))
	}, shell.Copy), area
}

func ways(s *webuitest.Screen, path string) int { return len(s.QueryAll(`a[href="` + path + `"]`)) }

func TestAHiddenPageLeavesTheMenuAndCanComeBack(t *testing.T) {
	s, area := at(t, "/budgets")
	s.Press("button", "All pages")
	s.WaitFor("the menu", func() bool { return ways(s, "/accounts") > 0 && ways(s, "/budgets") > 1 })
	before := ways(s, "/budgets")
	if has(s, "hidden from the menu")() {
		t.Error("a page of the menu is called hidden")
	}
	if _, err := area.SetPageHidden(t.Context(), "budgets", true); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("the page to leave the menu and the bar of a phone", func() bool { return ways(s, "/budgets") == 0 })
	s.WaitFor("the note", has(s, "Budgets is hidden from the menu. Its address still works."))
	if !has(s, "A page")() {
		t.Error("the page itself is gone")
	}
	s.Press("button", "Show it in the menu")
	s.WaitFor("the page to come back", func() bool { return ways(s, "/budgets") == before })
	s.WaitFor("the note to go", func() bool { return !has(s, "Its address still works")() })
}

func TestTheLookFollowsTheHousehold(t *testing.T) {
	s, area := at(t, "/")
	css := func() string {
		var out strings.Builder
		for _, style := range s.QueryAll("style") {
			out.WriteString(style.Text())
		}
		return out.String()
	}
	look := settings.Look{Corners: settings.CornersRound}
	if _, err := area.SetLook(t.Context(), look); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("round corners", func() bool { return strings.Contains(css(), "--fw-radius-lg:20px") })
	if _, err := area.SetLook(t.Context(), settings.Look{}); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("the standard look", func() bool { return !strings.Contains(css(), "--fw-radius-lg") })
}
