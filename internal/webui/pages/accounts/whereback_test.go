// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// Whoever moved money or updated a balance from the drawer of an account was left on the page, and had to find the
// account again to see what had become of it. "Cancel" did the same.
func TestAFormLeadsBackToTheAccountItCameFrom(t *testing.T) {
	const there = "Rainy Day Savings holds"
	for name, press := range map[string][]string{
		"edit, cancelled":             {"Edit", "Cancel"},
		"a balance, cancelled":        {"Update balance", "Cancel"},
		"a balance, confirmed":        {"Update balance", "Still right"},
		"moving money, cancelled":     {"Move money", "Cancel"},
		"a statement, not begun with": {"More", "Match with a statement", "Cancel"},
	} {
		t.Run(name, func(t *testing.T) {
			app, api := household(t, checking(), savings())
			s := open(t, app, api, "/accounts?open=savings")
			for _, button := range press {
				if button == "Match with a statement" {
					s.Press("menuitem", button)
					continue
				}
				inDrawer(s, button)
			}
			s.WaitFor("the account again", func() bool { return title(s) == "Rainy Day Savings" && has(s, there)() })
		})
	}
	app, api := household(t, checking(), savings())
	s := open(t, app, api, "/accounts?open=savings")
	inDrawer(s, "Move money")
	s.Field("To").Change("checking")
	enter(s, "Amount", "10")
	inDrawer(s, "Move money")
	s.WaitFor("the account with its new balance", has(s, "Rainy Day Savings holds $9,300."))
}

// A group that was opened from the page led to the list of all groups, where nobody had been.
func TestAGroupLeadsBackToWhereItWasOpened(t *testing.T) {
	app, api := household(t, checking(), savings())
	kerneltest.Seed(t, app.Fixture, kernel.AccountGroups, domain.AccountGroup{ID: "family", Name: "Family", AccountIDs: []string{"savings"}})
	s := open(t, app, api, "/accounts?view=group")
	s.WaitFor("the group", has(s, "Family"))
	s.User.Click(s.QueryAll(`[aria-label="Edit \u2068Family\u2069"], [aria-label="Edit Family"]`)[0])
	inDrawer(s, "Cancel")
	s.WaitFor("the page", closed(s))

	s = open(t, app, api, "/accounts?open=groups")
	inDrawer(s, "Edit")
	s.WaitFor("the form", func() bool { return title(s) == "Edit group" })
	enter(s, "Name", "Us")
	inDrawer(s, "Save changes")
	s.WaitFor("the list of groups", func() bool { return title(s) == "Groups" && has(s, "Us1 account")() })
}

// title is what the open drawer is called.
func title(s *webuitest.Screen) string {
	if found := s.QueryAll(`[role="dialog"] h2`); len(found) > 0 {
		return found[0].Text()
	}
	return ""
}

// The form left an entry of its own in the history of the browser, so that Back showed the same drawer once more
// instead of the page.
func TestBackAfterAFormShowsNoDrawerTwice(t *testing.T) {
	for name, press := range map[string]string{"cancelled": "Cancel", "confirmed": "Still right"} {
		app, api := household(t, checking(), savings())
		s := open(t, app, api, "/accounts")
		s.WaitFor("the page", has(s, "Rainy Day Savings"))
		s.Press("link", "Rainy Day Savings")
		inDrawer(s, "Update balance")
		inDrawer(s, press)
		s.WaitFor("the account again", has(s, "Rainy Day Savings holds"))
		s.Router().Back()
		s.WaitFor(name+": the page after one press of Back", closed(s))
	}
}

// Whoever had chosen "12 months" and then edited the account found "6 months" again.
func TestAFormKeepsHowLongTheHistoryIs(t *testing.T) {
	app, api := household(t, checking(), savings())
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "first", AccountID: "savings", Date: time.Date(2024, time.May, 5, 0, 0, 0, 0, time.UTC), Amount: usd(1_00), Desc: "First"})
	s := open(t, app, api, "/accounts?open=savings")
	inDrawer(s, "12 months")
	s.WaitFor("a year", has(s, "Balance since Mar 18, 2025"))
	inDrawer(s, "Edit")
	s.WaitFor("the form", func() bool { return title(s) == "Edit Rainy Day Savings" })
	inDrawer(s, "Cancel")
	s.WaitFor("still a year", has(s, "Rainy Day Savings holds", "Balance since Mar 18, 2025"))
}

// Whoever changed the minimum payment of a card from Debt was left in the drawer of the card on Accounts, and whoever
// confirmed its balance on Accounts itself.
func TestAFormLeadsBackToThePageItCameFrom(t *testing.T) {
	for name, c := range map[string]struct{ form, press string }{
		"changed":     {"edit=savings", "Save changes"},
		"cancelled":   {"edit=savings", "Cancel"},
		"closed":      {"edit=savings", "Close"},
		"confirmed":   {"confirm=savings", "Still right"},
		"not matched": {"match=savings", "Cancel"},
		"not moved":   {"open=transfer&to=savings", "Cancel"},
	} {
		t.Run(name, func(t *testing.T) {
			app, api := household(t, checking(), savings())
			s := app.OpenAmong(t, map[string]router.PageFunc{
				"/accounts": page.Page(api),
				"/debt": func(context.Context, *router.Context) h.Node {
					return h.P(h.T("Everything you owe"))
				},
			}, "/debt?extra=50", page.Copy)
			s.Router().Navigate("/accounts?" + c.form)
			s.WaitFor("the form", func() bool { return title(s) != "" })
			if c.form == "edit=savings" && c.press == "Save changes" {
				enter(s, "Name", "Nest egg")
			}
			if c.press == "Close" {
				s.Press("button", "Close")
			} else {
				inDrawer(s, c.press)
			}
			s.WaitFor("the page it came from", has(s, "Everything you owe"))
			if at := s.Router().Location(rx.Untracked()); at.RawQuery != "extra=50" {
				t.Errorf("it is at %+v", at)
			}
		})
	}
}

// A drawer to read stays on its page when it is closed, and so does a form whose address somebody typed.
func TestWhatWasNotAFormFromAnotherPageStaysHere(t *testing.T) {
	app, api := household(t, checking(), savings())
	s := app.OpenAmong(t, map[string]router.PageFunc{
		"/accounts": page.Page(api),
		"/debt": func(context.Context, *router.Context) h.Node {
			return h.P(h.T("Everything you owe"))
		},
	}, "/debt", page.Copy)
	s.Router().Navigate("/accounts?open=savings")
	s.WaitFor("the account", has(s, "Rainy Day Savings holds"))
	s.Press("button", "Close")
	s.WaitFor("the page of the accounts", func() bool { return closed(s)() && has(s, "Everyday Checking")() })
	s = open(t, app, api, "/accounts?edit=savings")
	s.WaitFor("the form", func() bool { return title(s) != "" })
	inDrawer(s, "Cancel")
	s.WaitFor("the account", has(s, "Rainy Day Savings holds"))
}

// Closing Edit with the drawer cross returns to the account drawer it was opened from, so Back closes it cleanly.
func TestCrossOnEditFromAccountDrawerReturnsToAccount(t *testing.T) {
	app, api := household(t, checking(), savings())
	s := open(t, app, api, "/accounts")
	s.WaitFor("list", has(s, "Rainy Day Savings"))
	s.Router().Navigate("/accounts?open=savings")
	s.WaitFor("account drawer", has(s, "Rainy Day Savings holds"))
	inDrawer(s, "Edit")
	s.WaitFor("edit form", func() bool { return s.Router().PeekQuery("edit") == "savings" })
	s.Press("button", "Close")
	s.WaitFor("back at account drawer", has(s, "Rainy Day Savings holds"))
	if got := s.Router().PeekQuery("open"); got != "savings" || s.Router().PeekQuery("edit") != "" {
		t.Fatalf("after Close, open=%q edit=%q, want open=savings", got, s.Router().PeekQuery("edit"))
	}
	s.Router().Back()
	s.Flush()
	if got := s.Router().PeekQuery("open"); got != "" {
		t.Errorf("after Back, open=%q, want empty", got)
	}
}
