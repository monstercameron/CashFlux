// SPDX-License-Identifier: MIT

package allocation

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

func modelInts(t *testing.T, cells []string) []int64 {
	t.Helper()
	out := make([]int64, len(cells))
	for i, cell := range cells {
		var err error
		if out[i], err = strconv.ParseInt(cell, 10, 64); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// TestAllocationPagesMatchTheProvedModel compares what Allocate offers and what it warns about with
// formal/lean/CashFlux/AllocationPages.lean, and tries every amount a warning suggests instead.
func TestAllocationPagesMatchTheProvedModel(t *testing.T) {
	seen := map[ConcernKind]int{}
	for i, line := range leanvectors.Lines(t, "allocation-pages.tsv") {
		cells := strings.Split(line, "\t")
		if len(cells) != 14 {
			t.Fatalf("line %d has %d columns", i+1, len(cells))
		}
		t.Run(fmt.Sprintf("line %d", i+1), func(t *testing.T) { seen[checkConcernLine(t, cells)]++ })
	}
	for _, kind := range []ConcernKind{"", ConcernShort, ConcernSpoken, ConcernGoals, ConcernKeep} {
		if seen[kind] < 5 {
			t.Errorf("only %d lines are about %q", seen[kind], kind)
		}
	}
}

func checkConcernLine(t *testing.T, cells []string) ConcernKind {
	head, tail := modelInts(t, cells[:3]), modelInts(t, cells[4:])
	owed, amount := tail[0], tail[4]
	spare, free, offered, kind, much := tail[5], tail[6], tail[7], tail[8], tail[9]
	fixed := map[string]money.Money{"account:broker": usd(tail[2]), "account:savings": usd(tail[3])}
	accounts := []domain.Account{holds("checking", domain.TypeChecking, usd(head[0])), holds("savings", domain.TypeSavings, usd(head[1])),
		holds("broker", domain.TypeInvestment, usd(100))}
	if owed > 0 {
		accounts = append(accounts, owes("visa", usd(-owed), 20))
		fixed["account:visa"] = usd(tail[1])
	}
	var goals []domain.Goal
	if cells[3] != "-" {
		for i, spec := range strings.Split(cells[3], ",") {
			v := modelInts(t, strings.Split(spec, ":"))
			goal := wish(fmt.Sprint("goal", i), usd(v[0]))
			goal.MonthlyContribution = usd(v[2])
			if v[1] > 0 {
				goal.Allocations = []domain.GoalAllocation{{AccountID: "checking", Amount: usd(v[1])}}
			}
			goals = append(goals, goal)
			fixed["goal:"+goal.ID] = usd(v[3])
		}
	}
	h := household(t, accounts, goals...)
	h.rule(t, func(*Rules) {})
	if head[2] > 0 {
		h.set(t, bills.KeepKey, usd(head[2]))
	}

	plan := h.plan(t, Ask{FromAccountID: "checking", Amount: some(amount), Fixed: fixed})
	if plan.Over != nil {
		t.Fatalf("the parts come to %v more than the amount", plan.Over)
	}
	same(t, "what is free in the account", plan.Source.Free, usd(free))
	same(t, "what can be spent", plan.Spendable, usd(max(spare-head[2], 0)))
	same(t, "what is offered", plan.Available, usd(offered))
	want := []ConcernKind{"", ConcernShort, ConcernSpoken, ConcernGoals, ConcernKeep}[kind]
	if want == "" {
		same(t, "the concern", plan.Concern, (*Concern)(nil))
		return want
	}
	if plan.Concern == nil {
		t.Fatalf("there is no concern, want %s about %d", want, much)
	}
	same(t, "the concern", plan.Concern.Kind, want)
	same(t, "its amount", plan.Concern.Amount, usd(much))
	if use := plan.Concern.Use; use != nil {
		if use.Amount >= amount || !use.IsPositive() {
			t.Errorf("it suggests %v instead of %d", use, amount)
		}
		if better := h.plan(t, Ask{FromAccountID: "checking", Amount: use}).Concern; better != nil && better.Kind == want {
			t.Errorf("the suggested %v raises %s about %v", use, better.Kind, better.Amount)
		}
	}
	return want
}
