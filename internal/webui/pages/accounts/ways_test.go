// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// A choice of one is no choice: without a named bank and without groups nothing stands above the lists.
func TestNoWayToGroupWithoutTwoOfThem(t *testing.T) {
	app, api := household(t, checking(), sapphire())
	s := open(t, app, api, "/accounts?view=bank")
	s.WaitFor("the lists by kind", has(s, "You own", "Cash and savings", "Cards"))
	if len(s.QueryAll("#view")) > 0 || has(s, "No bank named")() {
		t.Errorf("a household without a named bank can group by bank: %s", s.Text())
	}
}

// "Your accounts hold $300,000" was said of a house.
func TestNoAccountHoldsAHouse(t *testing.T) {
	fund := asset("fund", "Index Fund", domain.TypeInvestment, 50_000_00)
	house := asset("house", "Lake House", domain.TypeProperty, 300_000_00)
	for says, list := range map[string][]domain.Account{
		"Your accounts hold $50,000.":     {fund},
		"What you own comes to $350,000.": {fund, house},
	} {
		app, api := household(t, list...)
		s := open(t, app, api, "/accounts")
		s.WaitFor(says, has(s, says))
	}
	house.OwnerID, house.Scope = "ana", domain.ScopeIndividual
	fund.OwnerID, fund.Scope = "ben", domain.ScopeIndividual
	app, api := household(t, fund, house)
	s := open(t, app, api, "/accounts?member=ana")
	s.WaitFor("whose it is", has(s, "What Ana owns comes to $300,000."))
}
