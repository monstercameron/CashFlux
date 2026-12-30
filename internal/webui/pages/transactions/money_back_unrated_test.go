// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// What was spent in francs is not known, so nobody can say that more came back than was spent.
func TestMoneyBackBesideSpendingWithoutARate(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: "swiss", Name: "Alps", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "CHF", OpeningBalance: money.New(500_00, "CHF")})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "m1", AccountID: "swiss", Date: march(6), Payee: "Mix", Desc: "Mix", Amount: money.New(-50_00, "CHF"), CategoryID: "food"},
		domain.Transaction{ID: "m2", AccountID: "checking", Date: march(7), Payee: "Mix", Desc: "Mix", Amount: usd(20_00), CategoryID: "food", MoneyBack: true})

	s := real(t, app, "/transactions?q=Mix")
	s.WaitFor("the answer", has(s, "2 transactions match."))
	s.Rest()
	text := s.Text()
	if strings.Contains(text, "More came back than you spent") || !strings.Contains(text, "$20 came back.") {
		at := strings.Index(text, "2 transactions match.")
		t.Errorf("CHF 50 was spent and $20 came back, and the page says %q", text[at:min(at+170, len(text))])
	}

	// An event with the same two entries must not claim more came back than was spent either.
	kerneltest.Seed(t, app.Fixture, kernel.Events, domain.Event{ID: "ev", Name: "Alps Trip", Start: march(1), End: march(31)})
	kerneltest.Seed(t, app.Fixture, kernel.TxnLinks, domain.EventLink("ev", "m1", march(6)), domain.EventLink("ev", "m2", march(7)))
	se := real(t, app, "/transactions?event=ev")
	se.WaitFor("the event answer", has(se, "Alps Trip"))
	se.Rest()
	etext := se.Text()
	if strings.Contains(etext, "More came back than you spent") || !strings.Contains(etext, "$20 came back.") {
		at := strings.Index(etext, "Alps Trip")
		t.Errorf("event with CHF 50 spent and $20 back says %q", etext[max(at-40, 0):min(at+160, len(etext))])
	}
}
