// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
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
