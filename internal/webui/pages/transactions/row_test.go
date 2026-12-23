// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"strings"
	"testing"

	page "github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
)

// A transfer says both accounts in its title, which has the columns of the facts for itself then.
func TestTransferLeavesItsColumnsToTheTitle(t *testing.T) {
	s := open(t, page.Example(), "/transactions")
	s.WaitFor("the list", has(s, "Everyday Checking to Rainy Day Savings"))
	text := s.QueryAll(`[data-row="rainy"]`)[0].Text()
	if strings.Contains(text, "Transfer") || strings.Count(text, "Everyday Checking") > 1 {
		t.Errorf("the row says %q", text)
	}
}
