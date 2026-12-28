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
