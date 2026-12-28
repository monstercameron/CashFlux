// SPDX-License-Identifier: MIT

package allocation_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestPartsOfAPlan(t *testing.T) {
	usd := func(cents int64) *money.Money { m := money.New(cents, "USD"); return &m }
	plan := allocation.Plan{Places: []allocation.Place{
		{ID: "gets", Gets: usd(4000), Does: allocation.SetAside},
		{ID: "none", Gets: usd(0), Does: allocation.Transfer},
		{ID: "chosen", Gets: usd(0), Fixed: true, Does: allocation.Transfer},
		{ID: "unknown"},
	}}
	if got := plan.Takers(); len(got) != 2 || got[0].ID != "gets" || got[1].ID != "chosen" {
		t.Errorf("takers: %+v", got)
	}
	if !plan.Has(allocation.SetAside) || plan.Has(allocation.Transfer) || plan.Has(allocation.Stay) {
		t.Error("only what gets something counts as dealt with")
	}
}

func TestMisfit(t *testing.T) {
	usd := func(cents int64) *money.Money { m := money.New(cents, "USD"); return &m }
	for name, c := range map[string]struct {
		plan allocation.Plan
		want bool
	}{
		"nothing chosen":       {allocation.Plan{Places: []allocation.Place{{Gets: usd(5), Most: usd(4)}}}, false},
		"as much as it takes":  {allocation.Plan{Places: []allocation.Place{{Gets: usd(4), Most: usd(4), Fixed: true}}}, false},
		"without a limit":      {allocation.Plan{Places: []allocation.Place{{Gets: usd(4), Fixed: true}}}, false},
		"more than it takes":   {allocation.Plan{Places: []allocation.Place{{Gets: usd(5), Most: usd(4), Fixed: true}}}, true},
		"more than the amount": {allocation.Plan{Over: usd(1)}, true},
	} {
		if got := c.plan.Misfit(); got != c.want {
			t.Errorf("%s: misfit %t, want %t", name, got, c.want)
		}
	}
}

func TestSpentLeavesOutSavings(t *testing.T) {
	savings := money.New(3000, "USD")
	concern := allocation.Concern{Amount: money.New(5000, "USD")}
	if got, err := concern.Spent(); err != nil || got != concern.Amount {
		t.Errorf("without savings %v, %v", got, err)
	}
	concern.Savings = &savings
	if got, err := concern.Spent(); err != nil || got != money.New(2000, "USD") {
		t.Errorf("with savings %v, %v", got, err)
	}
}
