// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// The drawer of an account began with small grey text, where every other record begins with its answer.
func TestAnAccountBeginsWithItsAnswer(t *testing.T) {
	house := asset("house", "Lake House", domain.TypeProperty, 300_000_00)
	for id, says := range map[string][2]string{
		"savings":  {"Rainy Day Savings holds $9,310.", "$9,310"},
		"sapphire": {"You owe $612.40 on Sapphire Card.", "$612.40"},
		"house":    {"Lake House", "$300,000"},
	} {
		app, api := household(t, checking(), savings(), sapphire(), house)
		s := open(t, app, api, "/accounts?open="+id)
		s.WaitFor("the answer", func() bool { return len(s.QueryAll(`[role="dialog"] [data-answer] strong`)) == 1 })
		if got := s.QueryAll(`[role="dialog"] [data-answer]`)[0].Text(); !strings.HasPrefix(got, says[0]) {
			t.Errorf("%s begins with %q, want %q", id, got, says[0])
		}
		if got := s.QueryAll(`[role="dialog"] [data-answer] strong`)[0].Text(); got != says[1] {
			t.Errorf("%s: %q stands out, want %q", id, got, says[1])
		}
	}
}

// Editing was the entry "Edit details" of a menu, and its form did not say which account it was for.
func TestEditIsAButtonOfTheAccount(t *testing.T) {
	app, api := household(t, checking(), savings())
	s := open(t, app, api, "/accounts?open=savings")
	inDrawer(s, "Edit")
	s.WaitFor("the form", has(s, "Starting balance"))
	if got := s.QueryAll(`[role="dialog"] h2`)[0].Text(); got != "Edit \u2068Rainy Day Savings\u2069" && got != "Edit Rainy Day Savings" {
		t.Errorf("the form is called %q", got)
	}
	app.Identity.Become(domain.RoleViewer)
	s = open(t, app, api, "/accounts?open=savings")
	s.WaitFor("the account", has(s, "Rainy Day Savings holds"))
	for _, button := range s.QueryAll(`[role="dialog"] button`) {
		if strings.HasPrefix(button.Text(), "Edit") {
			t.Error("a viewer can press Edit")
		}
	}
}
