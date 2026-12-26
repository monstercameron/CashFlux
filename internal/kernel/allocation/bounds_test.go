// SPDX-License-Identifier: MIT

package allocation

import (
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestAllocationRefusesAmountsAboveMax(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(5000_00)},
		domain.Account{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", APY: 4},
	)
	api := New(f.Kernel)
	over := money.MaxMinor + 1
	quad := int64(5_000_000_000_000_000_000)

	// 1. SetRules refuses Most exceeding MaxMinor.
	rulesForm, err := api.Rules(t.Context())
	ok(t, err)
	for _, amt := range []int64{over, quad, math.MaxInt64} {
		r := rulesForm.Rules
		r.Most = some(amt)
		_, err := api.SetRules(t.Context(), r)
		refused(t, err, "most", ProblemMost)
	}

	// Boundary: Most at MaxMinor is accepted.
	rOK := rulesForm.Rules
	rOK.Most = some(money.MaxMinor)
	if _, err := api.SetRules(t.Context(), rOK); err != nil {
		t.Fatalf("SetRules at MaxMinor: %v", err)
	}

	// 2. Plan with Amount > MaxMinor does not allow sharing; Share refuses it with ProblemAmount.
	p, err := api.Plan(t.Context(), Ask{FromAccountID: "chk", Amount: some(over)})
	ok(t, err)
	if p.CanShare {
		t.Errorf("Plan > MaxMinor: CanShare=%v, want false", p.CanShare)
	}
	_, err = api.Share(t.Context(), Share{ID: "sh-over", Ask: Ask{FromAccountID: "chk", Amount: some(over)}, Stamp: p.Stamp})
	refused(t, err, "amount", ProblemAmount)

	// 3. Fixed amount exceeding MaxMinor is rejected as ProblemFixed.
	pFixed, err := api.Plan(t.Context(), Ask{
		FromAccountID: "chk",
		Amount:        some(100_00),
		Fixed:         map[string]money.Money{"account:sav": usd(over)},
	})
	ok(t, err)
	if pFixed.CanShare {
		t.Errorf("Plan with Fixed > MaxMinor allowed sharing")
	}
	_, err = api.Share(t.Context(), Share{
		ID:    "sh-fixed",
		Ask:   Ask{FromAccountID: "chk", Amount: some(100_00), Fixed: map[string]money.Money{"account:sav": usd(over)}},
		Stamp: pFixed.Stamp,
	})
	refused(t, err, "fixed", ProblemFixed)
}
