// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Joint Checking of the example household earns 0.1 % a year. That is no reason to leave a part of the
// money there while debts, goals and better accounts want it, so whatever the rules are, it is no place
// unless a step of Fix my finances wants a reserve, and the parts and the rest are the whole amount (#340).
func TestTheAccountTheMoneyComesFromIsNoPlaceInTheExample(t *testing.T) {
	_, host := emptyHost(t)
	if _, err := host.Setup.LoadSample(t.Context()); err != nil {
		t.Fatal(err)
	}
	const checking = "Joint Checking"
	amount := money.New(1_000_00, "USD")
	ask := allocation.Ask{Amount: &amount}
	sources, err := host.Allocation.Sources(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range sources {
		if source.Name == checking {
			ask.FromAccountID = source.AccountID
		}
	}
	if ask.FromAccountID == "" {
		t.Fatalf("%s is not among %+v", checking, sources)
	}
	for _, mix := range []string{allocation.MixPlan, allocation.MixBalanced, allocation.MixReturns, allocation.MixSafety, allocation.MixDebt, allocation.MixGoals} {
		for _, split := range []allocation.Split{allocation.Each, allocation.Order} {
			form, err := host.Allocation.Rules(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			form.Rules.MixID, form.Rules.Split = mix, split
			if _, err := host.Allocation.SetRules(t.Context(), form.Rules); err != nil {
				t.Fatal(err)
			}
			plan, err := host.Allocation.Plan(t.Context(), ask)
			if err != nil || len(plan.Places) == 0 {
				t.Fatalf("%s, %s: %+v, %v", mix, split, plan, err)
			}
			sum := plan.Rest
			for _, place := range plan.Places {
				if place.RecordID == ask.FromAccountID && !place.InPlan {
					t.Errorf("%s, %s: %s gets %v, where it stays", mix, split, place.Name, place.Gets)
				}
				if sum, err = sum.Add(*place.Gets); err != nil {
					t.Fatal(err)
				}
			}
			if sum != amount {
				t.Errorf("%s, %s: the parts and the rest are %v, want %v", mix, split, sum, amount)
			}
		}
	}
}
