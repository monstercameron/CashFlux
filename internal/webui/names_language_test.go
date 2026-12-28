// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"strings"
	"testing"
)

// The names of accounts are joined with "e" where the last one begins like Internet.
func TestTwoNamesAreJoinedAsInSpanish(t *testing.T) {
	books := livedBooks()
	for i, a := range books.Accounts { // nobody confirmed the balance of two for a long time
		books.Accounts[i].Name = "Hipoteca " + a.Name
		if a.BalanceAsOf = dayOf(2026, 3, 17); i < 2 {
			a.BalanceAsOf = dayOf(2025, 1, 2)
		}
		books.Accounts[i].BalanceAsOf = a.BalanceAsOf
	}
	c := settledIn(t, books)
	c.speakAlso(t, "es")
	if said := c.open(t, "/accounts", "es").said(); !strings.Contains(said, " e Hipoteca") || strings.Contains(said, " y Hipoteca") {
		t.Errorf("two names are not joined as Spanish joins them:\n%s", said)
	}
}
