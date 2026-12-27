// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func todoFilters() []design.Filter {
	return []design.Filter{
		{ID: "by", Label: kit.Lit("Arrange by"), Options: rx.Const([]kit.Option{{Value: "day", Label: kit.Lit("Day")}, {Value: "mine", Label: kit.Lit("My order")}})},
		{ID: "priority", Label: kit.Lit("Priority"), Options: rx.Const([]kit.Option{{Label: kit.Lit("Any")}, {Value: "high", Label: kit.Lit("Important")}})},
	}
}

func openFilters(t *testing.T, address string, views *design.ViewsOpts) *webuitest.Screen {
	return open(t, address, func(ctx context.Context, rc *router.Context) h.Node {
		return design.Filters(ctx, rc, design.FiltersOpts{
			Search: kit.Lit("Search to-dos"), Filters: todoFilters(), Matches: rx.Const("Show 14 to-dos"), Views: views,
		})
	})
}

func TestFiltersChangeTheAddressAtOnce(t *testing.T) {
	s := openFilters(t, "?month=2026-02", nil)
	s.Press("button", "Filters")
	s.Field("Priority").Change("high")
	s.WaitFor("the address", func() bool { return address(s) == "month=2026-02&open=filters&priority=high" })
	s.Field("Arrange by").Change("mine")
	s.Field("Arrange by").Change("day")
	s.WaitFor("the default to leave the address", func() bool { return address(s) == "month=2026-02&open=filters&priority=high" })
	s.Press("button", "Show 14 to-dos")
	s.WaitFor("the drawer to close", func() bool { return address(s) == "month=2026-02&priority=high" })
	s.Find("button", "Filters, 1 filter on")
}

func TestFiltersAreTakenOffByTheirChips(t *testing.T) {
	s := openFilters(t, "?month=2026-02&priority=high&by=mine", nil)
	s.Find("button", "Filters, 2 filters on")
	s.Press("button", "Remove Priority: Important")
	s.WaitFor("the filter to go", func() bool { return address(s) == "by=mine&month=2026-02" })
	s.WaitFor("the caret", func() bool { return s.FocusedID() == "filters-open" })

	s = openFilters(t, "?month=2026-02&priority=high&by=mine&q=gym", nil)
	s.Press("button", "Clear filters")
	s.WaitFor("nothing but the month", func() bool { return address(s) == "month=2026-02" })
	s.WaitFor("an empty search", func() bool { return s.QueryAll("#search")[0].Value() == "" })
}

func TestSearchFollowsTypingAndTheAddress(t *testing.T) {
	s := openFilters(t, "?q=gym", nil)
	s.WaitFor("the search", func() bool { found := s.QueryAll("#search"); return len(found) == 1 && found[0].Value() == "gym" })
	search := s.QueryAll("#search")[0]
	s.User.Type(search, " trial")
	s.WaitFor("the address", func() bool { return address(s) == "q=gym+trial" })
	if got := search.Value(); got != "gym trial" {
		t.Errorf("the field says %q", got)
	}
}

func TestSavedViews(t *testing.T) {
	names, active, shown := rx.NewEqual([]string{"House"}, nil), rx.New(""), rx.New(false)
	var mu sync.Mutex
	var did []string
	note := func(what string) func(string) {
		return func(name string) {
			mu.Lock()
			defer mu.Unlock()
			did = append(did, what+" "+name)
		}
	}
	s := openFilters(t, "?open=filters&priority=high", &design.ViewsOpts{
		Names: names.Get, Active: active.Get, Choose: note("choose"), Save: note("save"), Forget: note("forget"),
		Actions: func(t *rx.Track, name string) []widgets.Action {
			if shown.Get(t) {
				return []widgets.Action{{ID: "home", Label: kit.Lit("Take off Home"), OnClick: func() { note("take off")(name) }}}
			}
			return []widgets.Action{{ID: "home", Label: kit.Lit("Show on Home"), OnClick: func() { note("show")(name); shown.Set(true) }}}
		},
	})
	if strings.Contains(s.Text(), "Show on Home") {
		t.Error("there is no view in use yet")
	}
	s.Press("button", "Save this view")
	s.Fill("Name", "This week")
	s.Press("button", "Save")
	s.Field("Saved views").Change("House")
	active.Set("House")
	s.Press("button", "Show on Home")
	s.Press("button", "Take off Home")
	s.Press("button", "Forget this view")
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"save This week", "choose House", "show House", "take off House", "forget House"}; !slices.Equal(did, want) {
		t.Errorf("did %q, want %q", did, want)
	}
}

// The drawer of a page stays closed for the word that opens the filters.
func TestDrawerIgnoresTheFilters(t *testing.T) {
	s := open(t, "?open=filters", func(ctx context.Context, rc *router.Context) h.Node {
		return design.Drawer(ctx, design.DrawerOpts{
			Key: rx.At(rc.Query, design.OpenKey), Close: func() {}, Title: func(string) kit.Text { return kit.Lit("A record") },
			Body: func(context.Context, string, func()) h.Node { return h.P(h.T("the record")) },
		})
	})
	s.WaitFor("the page", func() bool { return len(s.QueryAll("#address")) == 1 })
	if len(s.QueryAll(`[role="dialog"]`)) != 0 {
		t.Error("the drawer of the page opened for the filters")
	}
}

func TestMultiFilterOpensOnClick(t *testing.T) {
	opts := []kit.Option{
		{Value: "a", Label: kit.Lit("Alpha")},
		{Value: "b", Label: kit.Lit("Beta")},
		{Value: "c", Label: kit.Lit("Gamma")},
		{Value: "d", Label: kit.Lit("Delta")},
		{Value: "e", Label: kit.Lit("Epsilon")},
		{Value: "f", Label: kit.Lit("Zeta")},
		{Value: "g", Label: kit.Lit("Eta")},
	}
	s := open(t, "?open=filters", func(ctx context.Context, rc *router.Context) h.Node {
		return design.Filters(ctx, rc, design.FiltersOpts{
			Filters: []design.Filter{{ID: "cat", Label: kit.Lit("Category"), Several: true, Options: rx.Const(opts)}},
			Matches: rx.Const("Done"),
		})
	})
	input := s.QueryAll(`#filter-cat`)[0]
	controls, _ := input.Attr("aria-controls")
	toggle := s.QueryAll(`button[aria-controls="` + controls + `"]`)
	if len(toggle) != 1 {
		t.Fatalf("expected chevron toggle button for multi-select filter, got %d", len(toggle))
	}
	s.User.Click(toggle[0])
	s.WaitFor("options shown", func() bool {
		exp, _ := input.Attr("aria-expanded")
		return exp == "true" && len(s.QueryAll(`[role="option"]`)) == len(opts)
	})
	s.Press("option", "Beta")
	s.WaitFor("address updated", func() bool { return address(s) == "open=filters&cat=b" })
	s.Press("button", "Remove Beta")
	s.WaitFor("removed", func() bool { return address(s) == "open=filters" })
}

func TestFiltersReadyHoldsDrawerUntilLoaded(t *testing.T) {
	ready := rx.New(false)
	opts := rx.NewEqual([]kit.Option{{Label: kit.Lit("Any")}}, nil)
	s := open(t, "", func(ctx context.Context, rc *router.Context) h.Node {
		return design.Filters(ctx, rc, design.FiltersOpts{
			Filters: []design.Filter{{ID: "account", Label: kit.Lit("Account"), Options: opts.Get}},
			Ready:   ready.Get,
			Matches: rx.Const("Done"),
		})
	})
	s.Press("button", "Filters")
	s.WaitFor("open query set", func() bool { return address(s) == "open=filters" })
	if len(s.QueryAll(`[role="dialog"]`)) != 0 {
		t.Fatal("filter drawer opened before Ready became true")
	}
	opts.Set([]kit.Option{{Label: kit.Lit("Any")}, {Value: "checking", Label: kit.Lit("Checking")}})
	ready.Set(true)
	s.WaitFor("drawer opens with loaded options", func() bool {
		return len(s.QueryAll(`[role="dialog"]`)) == 1 && strings.Contains(s.Text(), "Checking")
	})
}
