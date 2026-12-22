// SPDX-License-Identifier: MIT

package allocation

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

var even = domain.AllocationProfile{Returns: 1, Stability: 1, Liquidity: 1, DebtReduction: 1, GoalProgress: 1}

func (h home) look(t *testing.T, ask OldAsk) Old {
	t.Helper()
	before := h.Store.Dump()
	out, err := NewOld(h.Kernel).Look(t.Context(), ask)
	ok(t, err)
	same(t, "what is stored", h.Store.Dump(), before)
	return out
}

func TestTheOldScreenSharesOutAsItShows(t *testing.T) {
	h := household(t, []domain.Account{
		holds("checking", domain.TypeChecking, usd(500000)), owes("visa", usd(-20000), 20), owes("store", usd(-5000), 0),
	}, wish("trip", usd(30000)))
	ask := OldAsk{Amount: "600.00", Reserve: "100", Weights: domain.AllocationProfile{DebtReduction: 4, GoalProgress: 1, Liquidity: 1}, Fill: true}
	seen := h.look(t, ask)
	if seen.Unreadable || seen.Refused != nil || !seen.CanShare {
		t.Fatalf("it can be shared out: %+v", seen)
	}
	same(t, "in minor units", []int64{seen.Amount, seen.Reserve, seen.Most, seen.Shared, seen.Kept}, []int64{60000, 10000, 0, 50000, 10000})
	same(t, "the debt first, then what is easy to reach", order(seen.Plan), []string{"account:visa", "account:checking", "goal:trip"})
	same(t, "parts", parts(seen.Plan), map[string]int64{"account:visa": 20000, "account:checking": 30000, "goal:trip": 0})
	same(t, "counted", []any{seen.Goals, seen.Transfers, seen.ToGoals, seen.ToMove}, []any{0, 1, usd(0), usd(20000)})
	same(t, "over a year", seen.Yearly, []OldYearly{
		{Yearly: Yearly{PlaceID: "account:visa", Name: "The visa", Amount: some(4000)}, Takes: some(20000)},
		{Yearly: Yearly{PlaceID: "account:checking", Name: "The checking"}},
		{Yearly: Yearly{PlaceID: "goal:trip", Name: "The trip"}, Takes: some(30000)},
		{Yearly: Yearly{PlaceID: "account:store", Name: "The store"}},
	})

	if _, err := NewOld(h.Kernel).Carry(t.Context(), "one", ask, "another"); err != kernel.ErrConflict {
		t.Errorf("a plan nobody saw: %v", err)
	}
	receipt, err := NewOld(h.Kernel).Carry(t.Context(), "one", ask, seen.Stamp)
	ok(t, err)
	waits := kerneltest.All(t, h.Fixture, kernel.Earmarks)
	if len(waits) != 1 || waits[0].FromID != "checking" || waits[0].DestinationID != "visa" || waits[0].Amount != usd(20000) {
		t.Errorf("the transfer: %+v", waits)
	}
	_, err = h.Kernel.Undo(t.Context(), receipt)
	ok(t, err)
	if left := kerneltest.All(t, h.Fixture, kernel.Earmarks); len(left) != 0 {
		t.Errorf("after undo: %+v", left)
	}
}

func TestTheOldScreenCountsGoals(t *testing.T) {
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(500000))}, wish("trip", usd(30000)), wish("car", usd(90000)))
	seen := h.look(t, OldAsk{Amount: "200", Most: "50", Weights: domain.AllocationProfile{Stability: 1}})
	same(t, "parts", parts(seen.Plan), map[string]int64{"account:checking": 5000, "goal:car": 5000, "goal:trip": 5000})
	same(t, "counted", []any{seen.Goals, seen.Transfers, seen.ToGoals, seen.ToMove, seen.Kept}, []any{2, 0, usd(10000), usd(0), int64(5000)})
}

func TestTheFirstTwoOverAYear(t *testing.T) {
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(500000)),
		holds("bank", domain.TypeSavings, usd(0), earns(4)), holds("other", domain.TypeSavings, usd(0), earns(4.5))})
	for amount, want := range map[string]struct {
		apart *money.Money
		near  bool
	}{"1000": {some(500), true}, "4000": {some(2000), false}, "": {}} {
		seen := h.look(t, OldAsk{Amount: amount, Weights: even})
		same(t, amount, []any{seen.Apart, seen.Near}, []any{want.apart, want.near})
	}
}

func TestWhatTheOldScreenRefuses(t *testing.T) {
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(500000)), owes("visa", usd(-20000), 20)})
	for name, tt := range map[string]struct {
		ask         OldAsk
		field, code string
	}{
		"nothing":           {OldAsk{Weights: even}, "amount", ProblemAmount},
		"no amount":         {OldAsk{Amount: "1.234", Weights: even}, "amount", ProblemAmount},
		"below zero":        {OldAsk{Amount: "5", Most: "-1", Weights: even}, "amount", ProblemAmount},
		"all held back":     {OldAsk{Amount: "5", Reserve: "9", Weights: even}, "amount", ProblemAmount},
		"nothing counts":    {OldAsk{Amount: "5"}, "weights", ProblemWeights},
		"more than is free": {OldAsk{Amount: "5000.01", Weights: even}, "amount", ProblemFree},
	} {
		t.Run(name, func(t *testing.T) {
			seen := h.look(t, tt.ask)
			refused(t, seen.Refused, tt.field, tt.code)
			_, err := NewOld(h.Kernel).Carry(t.Context(), "one", tt.ask, seen.Stamp)
			refused(t, err, tt.field, tt.code)
			if seen.CanShare {
				t.Error("it says that it can be shared out")
			}
		})
	}
	h = household(t, []domain.Account{holds("konto", domain.TypeChecking, money.New(500000, "EUR")), owes("visa", usd(-20000), 20)})
	seen := h.look(t, OldAsk{Amount: "5", Weights: even})
	refused(t, seen.Refused, "from", ProblemFrom)
	if len(seen.Places) != 2 || seen.Places[0].Gets != nil || seen.Available != usd(0) {
		t.Errorf("the places are shown without parts: %+v", seen.Plan)
	}
}

func TestOnlyWhoMayEditSharesOutOnTheOldScreen(t *testing.T) {
	h, _ := start(t)
	h.Identity.Become(domain.RoleViewer)
	seen := h.look(t, OldAsk{Amount: "1", Weights: even})
	if seen.CanEdit || seen.CanShare || seen.Refused != nil {
		t.Errorf("a viewer looks: %+v", seen)
	}
	h.Unreadable("a record is damaged on purpose")
	h.Store.Write(t, "goals", "x", "damaged")
	if _, err := NewOld(h.Kernel).Look(t.Context(), OldAsk{}); err == nil {
		t.Error("damaged records were read")
	}
}
