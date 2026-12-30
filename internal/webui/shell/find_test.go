// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package shell_test

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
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
	for words, want := range map[string]string{"mortgage": "DebtPage", "exchange rate": "CurrenciesSettings", "dark": "LookSettings", "erase": "Start over or eraseSettings", "reset": "Start over or eraseSettings",
		// What the menu has no name for, because it is part of another page.
		"workflow": "StudioPage", "taxes": "ReportsPage", "retirement": "PlanningPage", "afford": "PlanningPage", "envelope": "BudgetsPage", "savings": "GoalsPage", "currency": "CurrenciesSettings",
		// Export formats and backup keywords.
		"export": "Backup and filesSettings", "json": "Backup and filesSettings", "zip": "Backup and filesSettings", "sqlite": "Backup and filesSettings",
	} {
		typed(t, s, words)
		if got := listed(s); len(got) == 0 || got[0] != want {
			t.Errorf("%q finds %q, want %q first", words, got, want)
		}
	}
	// CSV also legitimately matches Imports (bank statement uploads), which sorts above Settings.
	typed(t, s, "csv")
	if got := listed(s); !slices.Contains(got, "Backup and filesSettings") {
		t.Errorf("%q finds %q, want %q included", "csv", got, "Backup and filesSettings")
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

type countingSearch struct {
	search.API
	calls atomic.Int64
}

func (c *countingSearch) Names(ctx context.Context) ([]search.Named, error) {
	c.calls.Add(1)
	return c.API.Names(ctx)
}

func TestTheSearchDoesNotReadBeforeOpening(t *testing.T) {
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Members, ana)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: "cafe", Name: "Café till", Currency: "USD"})
	counted := &countingSearch{API: search.New(app.Kernel)}
	area := settings.NewWithHost(app.Kernel, device{})
	layout := shell.Frame(shell.Areas{Household: household.New(app.Kernel, new(household.Memory), app.Tell), Pages: pages.New(app.Kernel), Settings: area, Search: counted})
	var at atomic.Pointer[router.Context]
	s := app.Open(t, "/{page...}", "/", func(ctx context.Context, rc *router.Context) h.Node {
		at.Store(rc)
		return h.Key(rc.Path, func(ctx context.Context, path string) h.Node {
			return layout(ctx, rc, h.Main(h.H1(h.T("Page "+path))))
		})
	}, shell.Copy)
	s.WaitFor("initial page", has(s, "Page /"))
	at.Load().Navigate("/accounts")
	s.WaitFor("accounts page", has(s, "Page /accounts"))
	if _, err := area.SetPageHidden(t.Context(), "about", true); err != nil {
		t.Fatal(err)
	}
	s.Flush()
	if got := counted.calls.Load(); got != 0 {
		t.Fatalf("search read Names %d times before opening, want 0", got)
	}

	ctrlK(s)
	typed(t, s, "cafe")
	if got := counted.calls.Load(); got != 1 {
		t.Fatalf("search read Names %d times on first open, want 1", got)
	}
	if got := listed(s); len(got) < 1 || got[0] != "Café tillAccount" {
		t.Fatalf("found %q, want Café till first", got)
	}
	// Closing and reopening without a commit reuses the cached names.
	ctrlK(s)
	s.WaitFor("closed", func() bool { return len(listed(s)) == 0 })
	ctrlK(s)
	typed(t, s, "cafe")
	if got := counted.calls.Load(); got != 1 {
		t.Errorf("reopening without commit read Names %d times, want 1", got)
	}
	ctrlK(s)
	s.WaitFor("closed again", func() bool { return len(listed(s)) == 0 })

	// A commit invalidates the cache so the next open sees the new record.
	if _, err := app.Do(t.Context(), kernel.Command{Name: "test.addAccount", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Accounts, domain.Account{ID: "vault", Name: "Rainy vault", Currency: "USD"})
	}}); err != nil {
		t.Fatal(err)
	}
	ctrlK(s)
	typed(t, s, "rainy")
	if got := counted.calls.Load(); got != 2 {
		t.Errorf("reopening after commit read Names %d times, want 2", got)
	}
	if got := listed(s); len(got) < 1 || got[0] != "Rainy vaultAccount" {
		t.Errorf("new account not found: %q", got)
	}
}
