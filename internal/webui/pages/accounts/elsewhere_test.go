// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// typedInto is what stands in the field of an account under "Update balances".
func typedInto(s *webuitest.Screen, id string) string {
	fields := s.QueryAll("#check-" + id)
	if len(fields) == 0 {
		return "there is no field"
	}
	value, _ := fields[0].Attr("value")
	return value
}

func arrives(t *testing.T, app *webuitest.App, account domain.Account) {
	t.Helper()
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, account)
	app.Tell(t.Context(), "sync.changed")
}

// A line of "Update balances" was folded, drawn anew or gone when another device changed its account, and the amount
// that somebody was typing there went with it.
func TestATypedAmountOutlivesAChangeElsewhere(t *testing.T) {
	start := func(t *testing.T) (*webuitest.App, accounts.API, *webuitest.Screen) {
		app, api := household(t, old(checking()), old(savings()))
		s := open(t, app, api, "/accounts?open=confirm")
		enter(s, "Rainy Day Savings", "9,420")
		return app, api, s
	}
	saves := func(t *testing.T, api accounts.API, s *webuitest.Screen) {
		t.Helper()
		if got := typedInto(s, "savings"); got != "9,420" {
			t.Fatalf("the field has %q", got)
		}
		s.Press("button", "Save Rainy Day Savings")
		s.WaitFor("the line to close", has(s, "Rainy Day Savings: now"))
		if got := today(t, api, "savings").Amount; got != 9_420_00 {
			t.Errorf("the account holds %d", got)
		}
	}
	t.Run("confirmed", func(t *testing.T) {
		_, api, s := start(t)
		if _, err := api.ConfirmBalances(t.Context(), "savings"); err != nil {
			t.Fatal(err)
		}
		s.WaitFor("what the other device did", has(s, "$9,310 now. Last confirmed today."))
		saves(t, api, s)
	})
	t.Run("another currency", func(t *testing.T) {
		app, api, s := start(t)
		changed := old(savings())
		changed.Currency, changed.OpeningBalance.Currency = "EUR", "EUR"
		arrives(t, app, changed)
		s.WaitFor("what changed", has(s, "This account is in EUR now. Check the amount before you save it."))
		saves(t, api, s)
	})
	t.Run("archived", func(t *testing.T) {
		_, api, s := start(t)
		if _, err := api.SetArchived(t.Context(), "savings", true); err != nil {
			t.Fatal(err)
		}
		s.WaitFor("what became of it", has(s, "Rainy Day Savings was archived meanwhile. You typed 9,420, and that is not saved."))
		s.Press("button", "Restore Rainy Day Savings")
		s.WaitFor("the line", func() bool { return len(s.QueryAll("#check-savings")) == 1 })
		saves(t, api, s)
	})
	t.Run("deleted", func(t *testing.T) {
		_, api, s := start(t)
		if _, err := api.Remove(t.Context(), "savings"); err != nil {
			t.Fatal(err)
		}
		s.WaitFor("what became of it", has(s, "Rainy Day Savings was deleted meanwhile. You typed 9,420, and that is not saved."))
		s.Press("button", "Discard the amount for Rainy Day Savings")
		s.WaitFor("it to be gone", lacks(s, "You typed 9,420"))
	})
}

// "Update balance" of an account that was archived said that it no longer exists.
func TestABalanceOfAnArchivedAccount(t *testing.T) {
	app, api := household(t, old(checking()), putAway("old", "Old Savings"), asset("water", "Water", domain.TypeUtilities, 0))
	s := open(t, app, api, "/accounts?confirm=old")
	s.WaitFor("why there is no form", has(s, "Old Savings is archived", "Restore it to update its balance."))
	inDrawer(s, "Restore")
	s.WaitFor("the form", has(s, "Balance of Old Savings"))

	s = open(t, app, api, "/accounts?confirm=water")
	s.WaitFor("why there is no form", has(s, "There is no balance to confirm in Water"))
	inDrawer(s, "Open Water")
	s.WaitFor("the account", has(s, "Water holds"))

	s = open(t, app, api, "/accounts?confirm=never-there")
	s.WaitFor("that it does not exist", has(s, "This no longer exists"))
}

// The form for one balance keeps what is typed too.
func TestTheFormForOneBalanceKeepsTheAmount(t *testing.T) {
	app, api := household(t, old(savings()))
	s := open(t, app, api, "/accounts?confirm=savings")
	enter(s, "Balance of Rainy Day Savings", "9,420")
	changed := old(savings())
	changed.Name, changed.Currency, changed.OpeningBalance.Currency = "Euro Savings", "EUR", "EUR"
	arrives(t, app, changed)
	s.WaitFor("the new name", has(s, "Balance of Euro Savings"))
	s.Press("button", "Save")
	s.WaitFor("what changed", has(s, "This changed meanwhile and is now €9,310.00. Save again to use yours."))
	s.Press("button", "Save")
	s.WaitFor("the drawer to close", closed(s))
	if got := today(t, api, "savings"); got.Amount != 9_420_00 || got.Currency != "EUR" {
		t.Errorf("the account holds %v", got)
	}
}
