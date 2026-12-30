// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/webui/language"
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
// "You owe" / "In your favor" must be refused with guidance to omit the minus, while other
// non-negative fields keep "Enter zero or more.".
func TestPastedNegativeOnDebtFormIsRefused(t *testing.T) {
	const want = "Leave out the minus. “You owe” or “In your favor” says it already."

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

	t.Run("unicode minus, en dash, brackets, -0.00, and switching side with amount typed", func(t *testing.T) {
		app, api := household(t, sapphire())
		s := open(t, app, api, "/accounts?confirm=sapphire")
		for _, tc := range []struct{ typed, msg string }{
			{"\u2212$500.00", want},
			{"\u2013$500.00", "Type a number"},
			{"($500.00)", "Type a number"},
		} {
			enter(s, "Balance of Sapphire Card", tc.typed)
			s.PressInDrawer("Save")
			s.WaitFor(tc.typed+" refused", has(s, tc.msg))
		}
		// Switching "You owe" -> "In your favor" with -$500.00 already typed must keep refusing it.
		enter(s, "Balance of Sapphire Card", "-$500.00")
		s.PressInDrawer("Save")
		s.WaitFor("negative refused before switch", has(s, want))
		s.Find("radio", "In your favor").Click()
		s.PressInDrawer("Save")
		s.WaitFor("negative still refused after switch", has(s, want))
		if entries := kerneltest.All(t, app.Fixture, kernel.History); len(entries) > 0 {
			t.Fatalf("refused inputs saved history: %+v", entries)
		}
		// -0.00 is zero and accepted as $0.00.
		enter(s, "Balance of Sapphire Card", "-0.00")
		s.PressInDrawer("Save")
		s.WaitFor("drawer closes for -0.00", closed(s))
		if got := today(t, api, "sapphire"); !got.IsZero() {
			t.Fatalf("balance after -0.00 = %v, want 0", got)
		}
	})

	t.Run("edit loan starting balance negative while In your favor shows no bogus preview", func(t *testing.T) {
		apr := 12.0
		loan := asset("car", "Car Loan", domain.TypeLoan, -10_000_00)
		loan.Class, loan.LiabilitySign = domain.ClassLiability, domain.LiabilityNegativeOwed
		loan.BalanceAsOf = time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
		loan.InterestRateAPR = &apr
		app, api := household(t, checking(), loan)
		kerneltest.Seed(t, app.Fixture, kernel.Transactions,
			domain.Transaction{
				ID: "p-in", AccountID: "car", TransferAccountID: "checking", TransferGroupID: "tg-1",
				Date: time.Date(2026, time.February, 5, 0, 0, 0, 0, time.UTC), Amount: usd(500_00),
			},
			domain.Transaction{
				ID: "p-out", AccountID: "checking", TransferAccountID: "car", TransferGroupID: "tg-1",
				Date: time.Date(2026, time.February, 5, 0, 0, 0, 0, time.UTC), Amount: usd(-500_00),
			},
			domain.Transaction{
				ID: repay.InterestPrefix + "car-2026-02", AccountID: "car",
				Date: time.Date(2026, time.February, 5, 0, 0, 0, 0, time.UTC), Amount: usd(-100_00),
			},
		)
		s := open(t, app, api, "/accounts?edit=car")
		s.Field("Kind")
		if !has(s, "Starting balance")() {
			inDrawer(s, "More choices")
		}
		s.WaitFor("starting balance shown", has(s, "Starting balance"))
		s.Find("radio", "In your favor").Click()
		enter(s, "Starting balance", "-$500.00")
		time.Sleep(350 * time.Millisecond)
		s.PressInDrawer("Save changes")
		s.WaitFor("negative refused", has(s, want))
		if text := s.Text(); strings.Contains(text, "recorded month") {
			t.Fatalf("negative starting balance produced a bogus interest preview: %s", text)
		}
		if entries := kerneltest.All(t, app.Fixture, kernel.History); len(entries) > 0 {
			t.Fatalf("negative debt starting balance was saved: %+v", entries)
		}
	})

	t.Run("add debt negative balance keeps Enter zero or more", func(t *testing.T) {
		app, api := household(t, checking())
		s := open(t, app, api, "/accounts?open=new&kind=credit_card")
		s.Field("Name").Input("New Card")
		enter(s, "How much do you owe now?", "-$500.00")
		inDrawer(s, "Add account")
		s.WaitFor("negative refused", has(s, "Enter zero or more."))
		if entries := kerneltest.All(t, app.Fixture, kernel.History); len(entries) > 0 {
			t.Fatalf("negative new debt was saved: %+v", entries)
		}
	})

	t.Run("other negative fields keep Enter zero or more", func(t *testing.T) {
		app, api := household(t, sapphire())
		s := open(t, app, api, "/accounts?edit=sapphire")
		enter(s, "Credit limit", "-500")
		s.PressInDrawer("Save changes")
		s.WaitFor("negative credit limit refused", has(s, "Enter zero or more."))
		if has(s, want)() {
			t.Fatalf("credit limit wrongly used debt-sign message: %s", s.Text())
		}
	})

	t.Run("Spanish wording explains omitting the minus", func(t *testing.T) {
		spanish, err := language.Read("es")
		if err != nil {
			t.Fatal(err)
		}
		if got, wantES := spanish.Kernel[accounts.ProblemDebtSign], "Quita el signo menos. «Debes» o «A tu favor» ya lo indica."; got != wantES {
			t.Errorf("es %s = %q, want %q", accounts.ProblemDebtSign, got, wantES)
		}
	})
}
