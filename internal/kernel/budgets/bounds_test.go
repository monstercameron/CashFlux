// SPDX-License-Identifier: MIT

package budgets_test

import (
	"errors"
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestProposalRefusesAmountsAboveMax(t *testing.T) {
	_, api := planned(t)
	april := date(4, 1)
	over := money.MaxMinor + 1
	quad := int64(5_000_000_000_000_000_000)

	for name, tc := range map[string]struct {
		ask   budgets.PlanAsk
		field string
	}{
		"kept existing budget over max":    {budgets.PlanAsk{Day: april, Kept: map[string]money.Money{"food": usd(over)}}, "food"},
		"kept existing budget quadrillion": {budgets.PlanAsk{Day: april, Kept: map[string]money.Money{"food": usd(quad)}}, "food"},
		"kept existing budget MaxInt64":    {budgets.PlanAsk{Day: april, Kept: map[string]money.Money{"food": usd(math.MaxInt64)}}, "food"},
		"kept new category over max":       {budgets.PlanAsk{Day: april, Kept: map[string]money.Money{"pets": usd(over)}}, "pets"},
		"max cap over max":                 {budgets.PlanAsk{Day: april, Max: ptr(usd(over))}, "amount"},
		"max cap MaxInt64":                 {budgets.PlanAsk{Day: april, Max: ptr(usd(math.MaxInt64))}, "amount"},
	} {
		_, err := api.Proposal(t.Context(), tc.ask)
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) || len(invalid.Problems) == 0 ||
			invalid.Problems[0].Code != budgets.ProblemTooLarge || invalid.Problems[0].Field != tc.field {
			t.Errorf("%s: got %v, want %s=%s", name, err, tc.field, budgets.ProblemTooLarge)
		}
	}

	// Boundary: MaxMinor is accepted in Kept and Max.
	if _, err := api.Proposal(t.Context(), budgets.PlanAsk{
		Day:  april,
		Kept: map[string]money.Money{"food": usd(money.MaxMinor)},
	}); err != nil {
		t.Fatalf("Proposal at MaxMinor: %v", err)
	}
}
