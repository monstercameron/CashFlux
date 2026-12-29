// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestElsewhereChipShowsInWords(t *testing.T) {
	s := webuitest.New(t).Open(t, "/transactions", "/transactions?elsewhere=income&from=2026-01-01&to=2026-12-22", transactions.Page(transactions.Example()), transactions.Copy)
	s.WaitFor("the chip", func() bool {
		return strings.Contains(s.Text(), "Received in spending categories")
	})
}
