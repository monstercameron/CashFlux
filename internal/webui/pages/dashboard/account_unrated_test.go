// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package dashboard_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Everything on an account in francs is in its own answer, so nothing is left out of it.
func TestAPinnedViewOfAnAccountWithoutARate(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, domain.Account{ID: "swiss", Name: "Swiss", Class: domain.ClassAsset, Type: domain.TypeSavings,
		Currency: "CHF", OpeningBalance: money.New(500_00, "CHF"), BalanceAsOf: on(3, 1)})
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, domain.Transaction{ID: "pass", AccountID: "swiss", Date: on(3, 16), Payee: "Lift", Amount: money.New(-70_00, "CHF"), CategoryID: "food"})
	must(t)(transactions.New(h.Kernel).SaveView(t.Context(), "swiss", "Swiss", transactions.View{AccountIDs: []string{"swiss"}}))
	must(t)(h.api.PinView(t.Context(), "us:swiss", "swiss", "Swiss"))
	s := h.openOwn(t, "/")
	s.WaitFor("the sentence", has(s, "The account holds CHF 430. In this time CHF 0 went in and CHF 70 went out."))
	// Other parts of Home rightly say it of what they add up, so only what follows this sentence is looked at.
	_, after, _ := strings.Cut(s.Text(), "CHF 70 went out.")
	if strings.HasPrefix(strings.TrimPrefix(after, "March so far"), "That leaves out amounts in CHF") {
		t.Error("Home says that amounts in CHF are left out of a sentence that has all of them")
	}
}
