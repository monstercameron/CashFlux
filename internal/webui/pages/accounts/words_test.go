// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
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

// Beside "24.99%" stood "Interest per year (%)". The sign belongs to the field, which has no other place for it.
func TestAPercentIsSaidOnce(t *testing.T) {
	loan := sapphire()
	loan.InterestRateAPR = new(24.99)
	app, api := household(t, checking(), loan)
	s := open(t, app, api, "/accounts?open=sapphire")
	s.WaitFor("the rate", has(s, "Interest per year", "24.99%"))
	if got := inTheDrawer(s); strings.Contains(got, "(%)") {
		t.Errorf("the percent sign is there twice: %s", got)
	}
}

// "Goals have set aside $60 in Rainy Day Savings, which holds −$100." followed "is overdrawn by $100".
func TestAnOverdrawnAccountHoldsNothing(t *testing.T) {
	short := savings()
	short.OpeningBalance = usd(-100_00)
	app, api := household(t, checking(), short)
	kerneltest.Seed(t, app.Fixture, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", TargetAmount: usd(500_00), CurrentAmount: usd(60_00),
		Allocations: []domain.GoalAllocation{{AccountID: "savings", Amount: usd(60_00)}}})
	s := open(t, app, api, "/accounts?open=savings")
	s.WaitFor("the goals", has(s, "Goals have set aside $60 in Rainy Day Savings, which is overdrawn."))
}
