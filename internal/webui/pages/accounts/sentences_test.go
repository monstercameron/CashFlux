// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/language"
	"github.com/monstercameron/CashFlux/internal/webui/pages/accounts"
)

// The line under the picture of an account is one sentence or several. For a house it had no full stop, and
// for a card it had one.
func TestWhatHappenedThisMonthIsSaidInSentences(t *testing.T) {
	spanish, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	for tag, texts := range map[string]map[string]string{"en": accounts.Copy.Messages, "es": spanish.Messages} {
		for key, text := range texts {
			if (strings.HasPrefix(key, "web.accounts.flow") || strings.HasPrefix(key, "web.accounts.change.")) && !strings.HasSuffix(text, ".") {
				t.Errorf("%s: %s is no sentence: %q", tag, key, text)
			}
		}
	}
}

// These stand over a list or name several accounts: "No está en el dibujo: Ahorros y Efectivo" spoke of one.
func TestSpanishSpeaksOfSeveralAccounts(t *testing.T) {
	spanish, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	if got := spanish.Messages["web.accounts.archived"]; got != "Archivadas" {
		t.Errorf("the archived accounts stand under %q", got)
	}
	for _, key := range []string{"web.accounts.held.noRate", "web.accounts.held.leftOut"} {
		if text := spanish.Messages[key]; strings.HasPrefix(text, "No está ") || strings.Contains(text, " la dejas ") {
			t.Errorf("%s speaks of one account: %q", key, text)
		}
	}
}

// "עמל ($2,500)" was drawn as "(2,500$) עמל".
func TestAnAccountInHebrewLeavesItsAmountAsItIs(t *testing.T) {
	hebrew := savings()
	hebrew.Name = "חיסכון"
	app, api := household(t, checking(), hebrew)
	s := open(t, app, api, "/accounts?open=transfer")
	s.WaitFor("the name apart from its amount", func() bool { return strings.Contains(s.Text(), "\u2068חיסכון\u2069 (") })
}

// A list box without anything to choose is a fault for a screen reader. The sentence stands alone.
func TestNothingToTickIsASentenceAndNoListBox(t *testing.T) {
	app, api := household(t, checking())
	s := open(t, app, api, "/accounts?match=checking")
	s.Field("Last day").Change("2026-03-10")
	enter(s, "Balance on that day", "1,400")
	s.Press("button", "Next")
	s.WaitFor("the sentence", has(s, "There is nothing left to tick up to this day."))
	if len(s.QueryAll(`[role="listbox"]`)) != 0 {
		t.Error("there is a list box without a choice")
	}
}

// The sums go back to the last statement that matched, or to the first day. That is seldom a month.
func TestTheSumsOfAStatementDoNotSpeakOfAMonth(t *testing.T) {
	spanish, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := spanish.Messages["web.accounts.match.sums"], "Cómo se compone el saldo"; got != want {
		t.Errorf("in Spanish it says %q, not %q", got, want)
	}
	app, api := household(t, checking())
	spend(t, app, "Rent", "checking", -1_000_00, 3)
	s := open(t, app, api, "/accounts?match=checking")
	s.Field("Last day").Change("2026-03-10")
	enter(s, "Balance on that day", "1,400")
	s.Press("button", "Next")
	s.WaitFor("the sums", has(s, "How the balance adds up"))
}

// Part of the line is dotted, and nothing said what that means.
func TestTheDottedPartIsExplained(t *testing.T) {
	app, api := household(t, checking(), savings())
	kerneltest.Seed(t, app.Fixture, kernel.Recurring,
		domain.Recurring{ID: "rent", Label: "Rent", Amount: usd(-900_00), Cadence: domain.CadenceMonthly, NextDue: day(27), AccountID: "checking"})
	s := open(t, app, api, "/accounts?open=checking")
	s.WaitFor("the explanation", has(s, "The dotted part is what is expected until "))
	s = open(t, app, api, "/accounts?open=savings")
	s.WaitFor("the account", has(s, "Rainy Day Savings holds"))
	if has(s, "dotted part")() {
		t.Error("nothing is expected there, and the drawer explains a dotted part")
	}
}

// A bill in a currency without an exchange rate is in no expected balance, and nothing said so.
func TestTheExpectedPartNamesTheCurrencyThatItLeavesOut(t *testing.T) {
	app, api := household(t, checking())
	kerneltest.Seed(t, app.Fixture, kernel.Recurring,
		domain.Recurring{ID: "rent", Label: "Rent", Amount: usd(-900_00), Cadence: domain.CadenceMonthly, NextDue: day(27), AccountID: "checking"},
		domain.Recurring{ID: "flat", Label: "Flat in Oslo", Amount: money.New(-700_00, "NOK"), Cadence: domain.CadenceMonthly, NextDue: day(28), AccountID: "checking"})
	s := open(t, app, api, "/accounts?open=checking")
	s.WaitFor("the currency", has(s, "It leaves out payments in NOK, for which there is no exchange rate."))
}

// Spanish called the same thing "en descubierto" above the lists and "en números rojos" beside the spare money, and
// said that "1 cuenta no cuenta".
func TestSpanishSaysOneThingInOneWay(t *testing.T) {
	spanish, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	if text := spanish.Messages["web.accounts.spare.overdrawn"]; !strings.Contains(text, "en descubierto") {
		t.Errorf("an overdrawn account has another name beside the spare money: %q", text)
	}
	for _, key := range []string{"web.accounts.need.rate", "web.settings.alert.missingRate", "web.settings.rate.uncounted"} {
		if text := spanish.Plurals[key]["one"]; !strings.Contains(text, "fuera de los totales") {
			t.Errorf("%s: %q", key, text)
		}
	}
}

// The app has a name and is not "we".
func TestTheAppSpeaksOfItselfByName(t *testing.T) {
	if text := accounts.Copy.Messages["web.accounts.file.expiresHelp"]; !strings.HasPrefix(text, "CashFlux adds") {
		t.Errorf("before a document runs out: %q", text)
	}
}

// One account of kind "other" is "Otra" in Spanish, beside "Inmueble" and "Vehículo", while the group stays "Otras".
func TestSpanishNamesOneOtherAccountInTheSingular(t *testing.T) {
	spanish, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	if got := spanish.Messages["web.accounts.type.other"]; got != "Otra" {
		t.Errorf("web.accounts.type.other = %q, want %q", got, "Otra")
	}
}
