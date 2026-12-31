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

// Everything an account in a currency without a rate holds is in its own answer: nothing is left out.
func TestAnAccountWithoutARateLeavesNothingOut(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: "swiss", Name: "Alps", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "CHF", OpeningBalance: money.New(500_00, "CHF")})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "lift", AccountID: "swiss", Date: march(6), Payee: "Lift", Desc: "Lift", Amount: money.New(-70_00, "CHF"), CategoryID: "food"},
	)

	s := real(t, app, "/transactions?account=swiss")
	s.WaitFor("the answer", has(s, "Alps holds CHF 430 today. In this time CHF 0 went in and CHF 70 went out."))
	s.Rest()
	if strings.Contains(s.Text(), "That leaves out amounts in CHF") {
		t.Error("all of it is in CHF and counted, and the page says that amounts in CHF are left out")
	}

	// Left-out and later entries in the same currency still do not trigger a missing-rate sentence,
	// while the later entry is still named.
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "skip", AccountID: "swiss", Date: march(7), Payee: "Skip", Desc: "Skip", Amount: money.New(-10_00, "CHF"), CategoryID: "food", ExcludeFromReports: true},
		domain.Transaction{ID: "later", AccountID: "swiss", Date: march(28), Payee: "Later", Desc: "Later", Amount: money.New(-20_00, "CHF"), CategoryID: "food"},
	)
	s2 := real(t, app, "/transactions?account=swiss")
	s2.WaitFor("the answer with later", has(s2, "Alps holds CHF 420 today. In this time CHF 0 went in and CHF 80 went out.", "1 more is dated later and not counted yet."))
	s2.Rest()
	if strings.Contains(s2.Text(), "That leaves out amounts in CHF") || strings.Contains(s2.Text(), "left out of your reports") {
		t.Errorf("account answer should not mention missing CHF rate or left-out: %s", s2.Text())
	}

	// On the month view, CHF without a rate is still reported.
	sm := real(t, app, "/transactions")
	sm.WaitFor("month answer", has(sm, "CHF"))
	sm.Rest()
	if !strings.Contains(sm.Text(), "no exchange rate for CHF") {
		t.Errorf("month view stopped reporting missing CHF rate: %s", sm.Text())
	}
}
