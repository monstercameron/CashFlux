// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"strings"
	"testing"

	page "github.com/monstercameron/CashFlux/internal/webui/pages/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// inTheDrawer is what the open drawer says. The page behind it can say the same.
func inTheDrawer(s *webuitest.Screen) string {
	var out strings.Builder
	for _, drawer := range s.QueryAll(`[role="dialog"]`) {
		out.WriteString(drawer.Text())
	}
	return out.String()
}

// The page doubted what is owed on an old card, and the drawer of that card named an amount without any doubt.
func TestTheDrawerOfAnOldDebtHasTheQuestionToo(t *testing.T) {
	_, _, s := debts(t, "/accounts?open=card", page.Device{Copies: &shelf{}}, nil, fee())
	s.WaitFor("the question in the drawer", func() bool { return strings.Contains(inTheDrawer(s), needsAnswer) })
	inDrawer(s, "Decide")
	s.WaitFor("the answers", func() bool { return len(offers(s)) == 2 })
}

func TestAnotherAccountHasNoQuestion(t *testing.T) {
	_, _, s := debts(t, "/accounts?open=checking", page.Device{Copies: &shelf{}}, nil, fee())
	s.WaitFor("the question on the page", has(s, needsAnswer))
	s.WaitFor("the account", func() bool { return strings.Contains(inTheDrawer(s), "Everyday Checking holds") })
	if got := inTheDrawer(s); strings.Contains(got, needsAnswer) {
		t.Errorf("the drawer of another account asks about the old card: %s", got)
	}
}
