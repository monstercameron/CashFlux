// SPDX-License-Identifier: MIT

package allocation

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func rentOf(amount int64) domain.Recurring {
	return domain.Recurring{ID: "rent", Label: "Rent", Amount: usd(-amount), Cadence: domain.CadenceMonthly, NextDue: on(3, 28), AccountID: "checking"}
}

// Allocate offered $3,800.00 while Home said $2,800.00, and said nothing against it (#728).
func TestNothingIsOfferedThatHomeKeepsBack(t *testing.T) {
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(500000)), owes("visa", usd(-900000), 20)}, wish("trip", usd(900000)))
	h.rule(t, func(r *Rules) { r.Split = Order })
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, rentOf(120000))
	h.set(t, bills.KeepKey, usd(100000))

	p := h.plan(t, Ask{Amount: some(280000)})
	// 5,000 less 1,200 of rent less 1,000 to keep.
	if p.Available != usd(280000) || p.Spendable != usd(280000) || p.Short != nil || p.Concern != nil {
		t.Errorf("offers %v of %v, short %v, concern %+v", p.Available, p.Spendable, p.Short, p.Concern)
	}
	// A cent more, and 999.99 stay after the rent. To the goal or to the debt is the same: what is set
	// aside for a goal is not kept.
	for _, place := range []string{"goal:trip", "account:visa"} {
		p = h.plan(t, Ask{Amount: some(280001), Fixed: map[string]money.Money{place: usd(280001)}})
		if c := p.Concern; c == nil || c.Kind != ConcernKeep || c.Amount != usd(99999) || c.Use == nil || *c.Use != usd(280000) {
			t.Errorf("%s: concern %+v", place, c)
		}
	}
	// What stays in the account is kept: what no place takes, and what earns interest there.
	h = household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(500000)), owes("visa", usd(-280000), 20)})
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, rentOf(120000))
	h.set(t, bills.KeepKey, usd(100000))
	if p = h.plan(t, Ask{Amount: some(370000)}); p.Concern != nil || p.Rest != usd(90000) {
		t.Errorf("nobody takes the rest %v: concern %+v", p.Rest, p.Concern)
	}
	h = household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(500000), earns(1))})
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, rentOf(120000))
	h.set(t, bills.KeepKey, usd(100000))
	if p = h.plan(t, Ask{Amount: some(280001)}); p.Concern != nil || parts(p)["account:checking"] != 280001 {
		t.Errorf("staying: %v, concern %+v", parts(p), p.Concern)
	}
}

// apphost holds the same against what Home says.
func TestWhatIsMissingAndForWhat(t *testing.T) {
	trip := wish("trip", usd(120000))
	trip.TargetDate = on(6, 30) // four months: 300.00 a month
	aside := wish("car", usd(90000))
	aside.Allocations = []domain.GoalAllocation{{AccountID: "checking", Amount: usd(30000)}}
	for name, c := range map[string]struct {
		cash, rent, keep int64
		goals            []domain.Goal
		want             *Short
	}{
		"something is left":  {50000, 20000, 0, nil, nil},
		"nothing is missing": {50000, 50000, 0, nil, nil},
		"the bills":                 {50000, 60000, 0, nil, &Short{ShortBills, usd(10000)}},
		"all cash overdrawn":        {-50000, 10000, 0, nil, &Short{ShortBills, usd(60000)}},
		"what is set aside":         {50000, 40000, 0, []domain.Goal{aside}, &Short{ShortAside, usd(20000)}},
		"the goals":          {50000, 30000, 0, []domain.Goal{trip}, &Short{ShortGoals, usd(10000)}},
		"what to keep":       {50000, 20000, 45000, nil, &Short{ShortKeep, usd(15000)}},
	} {
		t.Run(name, func(t *testing.T) {
			h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(c.cash))}, c.goals...)
			kerneltest.Seed(t, h.Fixture, kernel.Recurring, rentOf(c.rent))
			if c.keep > 0 {
				h.set(t, bills.KeepKey, usd(c.keep))
			}
			p := h.plan(t, Ask{})
			same(t, "short", p.Short, c.want)
			if p.Short != nil && !p.Available.IsZero() {
				t.Errorf("short, and still offers %v", p.Available)
			}
		})
	}
	h := household(t, []domain.Account{owes("visa", usd(-2000), 20)})
	if p := h.plan(t, Ask{}); p.Short != nil || !p.Spendable.IsZero() || p.Source != nil {
		t.Errorf("without an account that holds cash: %+v", p)
	}
}
