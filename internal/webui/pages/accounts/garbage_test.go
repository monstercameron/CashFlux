// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// What a field cannot read is refused in the words of the app. "money: apply a rate to 1000000: money: amount overflow"
// and "parsing time "20266-03-04" as "2006-01-02"" stood there, and three spaces were no empty field.
func TestWhatAFieldCannotReadIsSaidInWords(t *testing.T) {
	const noDay = "This is no day in the calendar. Write the year with four digits."
	const noDayOfMonth = "Enter a day from 1 to 31, or leave this empty if there is none."
	for _, c := range []struct{ address, field, typed, press, says string }{
		{"?edit=sapphire", "Interest per year (%)", "1001", "Save changes", "Use a number from 0 to 1000."},
		{"?edit=sapphire", "Interest per year (%)", "-1", "Save changes", "Use a number from 0 to 1000."},
		{"?edit=sapphire", "Interest per year (%)", "9999999999999999999", "Save changes", "This number is too large"},
		{"?edit=sapphire", "Interest per year (%)", "1e-500", "Save changes", "Type a number, such as 1234"},
		{"?edit=sapphire", "Payment day", "0", "Save changes", noDayOfMonth},
		{"?edit=sapphire", "Payment day", "32", "Save changes", noDayOfMonth},
		{"?edit=sapphire", "Statement day", "00", "Save changes", noDayOfMonth},
		{"?edit=sapphire", "Payment day", "soon", "Save changes", "Type a number, such as 1234"},
		{"?open=transfer&account=checking&to=savings", "Day", "20266-03-04", "Move money", noDay},
		{"?match=checking", "Last day", "20266-03-04", "Next", noDay},
		{"?confirm=savings", "Day", "0001-01-01", "Save", noDay},
		{"?attach=checking", "Runs out on", "2026-02-31", "Attach document", noDay},
	} {
		t.Run(c.field+" "+c.typed, func(t *testing.T) {
			app, api := household(t, checking(), savings(), sapphire())
			s := open(t, app, api, "/accounts"+c.address)
			s.Field(c.field).Input(c.typed)
			s.PressInDrawer(c.press)
			s.WaitFor("why it is refused", has(s, c.says))
			for _, raw := range []string{"money:", "parsing time", "cannot parse"} {
				if text := s.Text(); strings.Contains(text, raw) {
					t.Errorf("the page has %q: %s", raw, text)
				}
			}
			if entries := kerneltest.All(t, app.Fixture, kernel.History); len(entries) > 0 {
				t.Errorf("something was saved: %+v", entries)
			}
		})
	}
	app, api := household(t, sapphire())
	s := open(t, app, api, "/accounts?edit=sapphire")
	s.Field("Interest per year (%)").Input("   ")
	s.PressInDrawer("Save changes")
	s.WaitFor("the form to close", lacks(s, "Save changes"))
	if rate := stored(t, app, "sapphire").InterestRateAPR; rate != nil {
		t.Errorf("spaces are a rate of %v", *rate)
	}
}

// The keypad of a phone may have a comma and no point.
func TestARateCanBeTypedWithAComma(t *testing.T) {
	app, api := household(t, sapphire())
	s := open(t, app, api, "/accounts?edit=sapphire")
	enter(s, "Interest per year (%)", "21,9")
	s.WaitFor("how the comma is read", has(s, "Read as 21.9"))
	s.PressInDrawer("Save changes")
	s.WaitFor("the form to close", lacks(s, "Save changes"))
	if rate := stored(t, app, "sapphire").InterestRateAPR; rate == nil || *rate != 21.9 {
		t.Errorf("21,9 was saved as %v", rate)
	}
}

func TestAnAmountThatIsTooLargeIsSaidInWords(t *testing.T) {
	const want = "That amount is too large. Enter a smaller amount."
	const huge = "92233720368547758.07"

	t.Run("add account", func(t *testing.T) {
		app, api := household(t, checking())
		s := open(t, app, api, "/accounts?open=new")
		s.Field("Name").Input("Huge Account")
		enter(s, "How much is in it now?", huge)
		inDrawer(s, "Add account")
		s.WaitFor("too large message", has(s, want))
	})

	t.Run("move money", func(t *testing.T) {
		app, api := household(t, checking(), savings())
		s := open(t, app, api, "/accounts?open=transfer&account=checking&to=savings")
		enter(s, "Amount", huge)
		s.Press("button", "Move money")
		s.WaitFor("too large message", has(s, want))
	})

	t.Run("update balances", func(t *testing.T) {
		app, api := household(t, checking(), sapphire())
		s := open(t, app, api, "/accounts?open=confirm")
		enter(s, "Sapphire Card", huge)
		s.Press("button", "Save Sapphire Card")
		s.WaitFor("too large message", has(s, want))
	})
}

// Pasting a negative balance such as "-$500.00" from a bank onto a debt form that already asks
// "You owe" / "In your favor" must be refused rather than silently flipping the sign.
func TestPastedNegativeOnDebtFormIsRefused(t *testing.T) {
	const want = "Enter zero or more."

	t.Run("update one balance while You owe", func(t *testing.T) {
		app, api := household(t, sapphire())
		s := open(t, app, api, "/accounts?confirm=sapphire")
		enter(s, "Balance of Sapphire Card", "-$500.00")
		s.PressInDrawer("Save")
		s.WaitFor("negative refused", has(s, want))
		if entries := kerneltest.All(t, app.Fixture, kernel.History); len(entries) > 0 {
			t.Fatalf("negative debt balance was saved: %+v", entries)
		}
	})

	t.Run("update one balance while In your favor", func(t *testing.T) {
		app, api := household(t, sapphire())
		s := open(t, app, api, "/accounts?confirm=sapphire")
		s.Find("radio", "In your favor").Click()
		enter(s, "Balance of Sapphire Card", "-$500.00")
		s.PressInDrawer("Save")
		s.WaitFor("negative refused", has(s, want))
		if entries := kerneltest.All(t, app.Fixture, kernel.History); len(entries) > 0 {
			t.Fatalf("negative in-favor debt balance was saved: %+v", entries)
		}
	})

	t.Run("update balances list", func(t *testing.T) {
		app, api := household(t, checking(), sapphire())
		s := open(t, app, api, "/accounts?open=confirm")
		enter(s, "Sapphire Card", "-$500.00")
		s.Press("button", "Save Sapphire Card")
		s.WaitFor("negative refused", has(s, want))
		if entries := kerneltest.All(t, app.Fixture, kernel.History); len(entries) > 0 {
			t.Fatalf("negative debt balance in list was saved: %+v", entries)
		}
	})

	t.Run("match with a statement", func(t *testing.T) {
		app, api := household(t, sapphire())
		s := open(t, app, api, "/accounts?match=sapphire")
		enter(s, "Balance on that day", "-$500.00")
		s.PressInDrawer("Next")
		s.WaitFor("negative refused", has(s, want))
		if entries := kerneltest.All(t, app.Fixture, kernel.History); len(entries) > 0 {
			t.Fatalf("negative debt statement was kept: %+v", entries)
		}
	})
}
