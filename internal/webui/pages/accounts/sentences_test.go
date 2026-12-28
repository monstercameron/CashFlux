// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"strings"
	"testing"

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
