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

// A warning stood below the picture and the buttons, where nobody saw it.
func TestAWarningComesFirstInTheDrawer(t *testing.T) {
	overdrawn, over := checking(), sapphire()
	overdrawn.OpeningBalance, over.OpeningBalance, over.CreditLimit = usd(-1_820_00), usd(-12_000_00), usd(10_000_00)
	app, api := household(t, overdrawn, savings(), over)
	for id, warning := range map[string]string{
		"checking": "Move at least $1,820 into Everyday Checking to cover it.",
		"sapphire": "over its limit of $10,000",
	} {
		s := open(t, app, api, "/accounts?open="+id)
		s.WaitFor("the account", has(s, warning, "Update balance", "Balance over time"))
		rest := s.QueryAll(`[role="dialog"]`)[0].Text()
		for _, next := range []string{warning, "Update balance", "Balance over time"} {
			_, after, ok := strings.Cut(rest, next)
			if !ok {
				t.Errorf("%s: %q does not come next in %q", id, next, rest)
			}
			rest = after
		}
	}
}

// A warning offered "Move money" and "Pay", and the buttons of the account offered them once more.
func TestNoButtonOfTheDrawerIsThereTwice(t *testing.T) {
	overdrawn, over := checking(), sapphire()
	overdrawn.OpeningBalance, over.OpeningBalance, over.CreditLimit = usd(-1_820_00), usd(-12_000_00), usd(10_000_00)
	for name, c := range map[string]struct {
		account domain.Account
		button  string
	}{
		"overdrawn":       {overdrawn, "Move money"},
		"over its limit":  {over, "Pay"},
		"nothing to warn": {checking(), "Move money"},
	} {
		app, api := household(t, c.account, savings())
		s := open(t, app, api, "/accounts?open="+c.account.ID)
		s.WaitFor("the account", has(s, "Balance over time"))
		times := map[string]int{}
		for _, el := range s.QueryAll(`[role="dialog"] button, [role="dialog"] a`) {
			times[strings.TrimSpace(el.Text())]++
		}
		for _, button := range []string{c.button, "Update balance", "Transactions"} {
			if times[button] != 1 {
				t.Errorf("%s: %q is there %d times", name, button, times[button])
			}
		}
	}
}
