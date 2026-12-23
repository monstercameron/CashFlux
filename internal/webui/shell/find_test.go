// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package shell_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/kernel/search"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/shell"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// searching opens a page that says its own address, in a household that has a few records.
func searching(t *testing.T, role domain.MemberRole) (*webuitest.Screen, settings.API) {
	t.Helper()
	app := webuitest.New(t)
	app.Identity.Become(role)
	kerneltest.Seed(t, app.Fixture, kernel.Members, ana)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "cafe", Name: "Café till", Currency: "USD"}, domain.Account{ID: "old", Name: "Café of last year", Currency: "USD", Archived: true})
	kerneltest.Seed(t, app.Fixture, kernel.Budgets, domain.Budget{ID: "out & about", Name: "Going out", Period: domain.PeriodMonthly, Limit: money.New(10000, "USD")})
	kerneltest.Seed(t, app.Fixture, kernel.CustomPages, domain.CustomPage{ID: "p1", Name: "Our house", Slug: "our-house"})
	area := settings.NewWithHost(app.Kernel, device{})
	layout := shell.Frame(shell.Areas{Household: household.New(app.Kernel, new(household.Memory), app.Tell), Pages: pages.New(app.Kernel), Settings: area, Search: search.New(app.Kernel)})
	return app.Open(t, "/{page...}", "/", func(ctx context.Context, rc *router.Context) h.Node {
		return layout(ctx, rc, h.Main(h.H1(h.T("A page")), h.P(h.Text(func(t *rx.Track) string { at := rc.Location(t); return "At " + at.Path + "?" + at.RawQuery + "." }))))
	}, shell.Copy), area
}

// ctrlK presses the key of the search.
func ctrlK(s *webuitest.Screen) {
	s.DispatchDocumentEventData("keydown", testkit.EventData{Key: "k", CtrlKey: true})
	s.Flush()
}

// listed are the entries of the search, each with what it is.
func listed(s *webuitest.Screen) []string {
	var out []string
	for _, option := range s.QueryAll(`[role="option"]`) {
		out = append(out, option.Text())
	}
	return out
}

func typed(t *testing.T, s *webuitest.Screen, text string) *testkit.TestEl {
	t.Helper()
	field := s.Find("combobox", "Find a page or a name")
	field.Input(text)
	s.Flush()
	return field
}

func TestTheSearchOpensWithAKeyAndFollowsTheKeyboard(t *testing.T) {
	s, _ := searching(t, domain.RoleOwner)
	ctrlK(s)
	field := typed(t, s, "")
	first := listed(s)
	for _, want := range []string{"HomePage", "Our housePage", "Add transactionAction"} {
		if !slices.Contains(first, want) {
			t.Errorf("%q is not listed at once: %q", want, first)
		}
	}
	if slices.ContainsFunc(first, func(e string) bool { return strings.Contains(e, "Café") }) {
		t.Error("the records are listed before somebody types")
	}
	typed(t, s, "CAFE")
	if got, want := listed(s), []string{"Café tillAccount", "Café of last yearAccount, archived", "Look for these words in all transactions"}; !slices.Equal(got, want) {
		t.Errorf("found %q, want %q", got, want)
	}
	field.KeyDown("ArrowDown") // the first one is chosen from the start
	field.KeyDown("Enter")
	s.WaitFor("the account", has(s, "At /accounts?open=old."))
	s.WaitFor("the list to close", func() bool { return len(listed(s)) == 0 })

	// The same key closes it, and what was typed before is gone the next time.
	ctrlK(s)
	s.WaitFor("the list", func() bool { return slices.Equal(listed(s), first) })
	ctrlK(s)
	s.WaitFor("the list to close again", func() bool { return len(listed(s)) == 0 })
}

func TestTheSearchTakesClicks(t *testing.T) {
	s, _ := searching(t, domain.RoleOwner)
	s.Press("button", "Search")
	typed(t, s, "out going")
	s.User.Click(s.QueryAll(`[role="option"]`)[0])
	s.WaitFor("the budget", has(s, "At /budgets?open=out+%26+about."))

	s.Press("button", "Search")
	typed(t, s, "corner shop")
	if got := listed(s); len(got) != 1 {
		t.Fatalf("found %q", got)
	}
	s.User.Click(s.QueryAll(`[role="option"]`)[0])
	s.WaitFor("the transactions", has(s, "At /transactions?months=all&q=corner+shop."))
}

func TestTheSearchFindsOtherNamesAndSettings(t *testing.T) {
	s, _ := searching(t, domain.RoleOwner)
	ctrlK(s)
	for words, want := range map[string]string{"mortgage": "DebtPage", "exchange rate": "CurrenciesSettings", "dark": "LookSettings"} {
		typed(t, s, words)
		if got := listed(s); len(got) == 0 || got[0] != want {
			t.Errorf("%q finds %q, want %q first", words, got, want)
		}
	}
}

func TestTheSearchLeavesOutWhatCannotBeDone(t *testing.T) {
	s, area := searching(t, domain.RoleOwner)
	if _, err := area.SetPageHidden(t.Context(), "budgets", true); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("the page to leave the menu", func() bool { return ways(s, "/budgets") == 0 })
	ctrlK(s)
	typed(t, s, "budget")
	if got := listed(s); len(got) != 1 {
		t.Errorf("a hidden page is found: %q", got)
	}

	s, _ = searching(t, domain.RoleViewer)
	ctrlK(s)
	typed(t, s, "add")
	if got := listed(s); len(got) != 1 {
		t.Errorf("somebody who may only look is offered %q", got)
	}
}
