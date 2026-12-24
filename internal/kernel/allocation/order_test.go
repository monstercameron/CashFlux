// SPDX-License-Identifier: MIT

package allocation

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// shuffled returns the elements in another order.
func shuffled[T any](random *rand.Rand, all []T) []T {
	out := slices.Clone(all)
	random.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// The order of the places and what each one gets do not depend on the order in which the records are
// read, also when places have the same points and the same name (#340).
func TestTheOrderOfTheRecordsDoesNotMatter(t *testing.T) {
	random := rand.New(rand.NewPCG(340, 1))
	ties := 0
	for range 150 {
		var accounts []domain.Account
		var goals []domain.Goal
		for _, id := range []string{"a", "b", "c", "d", "e", "f"}[:2+random.Int64N(5)] {
			var account domain.Account
			// Few rates and few names, so that many places are alike.
			switch percent := float64(5 * random.Int64N(3)); random.Int64N(3) {
			case 0:
				account = owes(id, usd(-1-random.Int64N(300_000)), percent)
			case 1:
				account = holds(id, domain.TypeSavings, usd(random.Int64N(500_000)), earns(percent))
			default:
				account = holds(id, domain.TypeChecking, usd(random.Int64N(500_000)))
			}
			account.Name = []string{"One", "Two"}[random.Int64N(2)]
			accounts = append(accounts, account)
		}
		for _, id := range []string{"x", "y", "z"}[:random.Int64N(4)] {
			goal := wish(id, usd(1+random.Int64N(200_000)))
			goal.Name = "Trip"
			if random.Int64N(2) == 0 {
				goal.TargetDate = on(time.Month(4+random.Int64N(8)), 1)
			}
			goals = append(goals, goal)
		}
		mix, split := []string{MixPlan, MixBalanced, MixDebt}[random.Int64N(3)], []Split{Each, Order}[random.Int64N(2)]
		amount := some(1 + random.Int64N(600_000))
		var first Plan
		for turn := range 3 {
			h := household(t, shuffled(random, accounts), shuffled(random, goals)...)
			h.rule(t, func(r *Rules) { r.MixID, r.Split = mix, split })
			p := h.plan(t, Ask{Amount: amount})
			if turn == 0 {
				first = p
				if slices.ContainsFunc(p.Places, func(a Place) bool {
					return slices.ContainsFunc(p.Places, func(b Place) bool { return a.ID != b.ID && a.Score == b.Score && a.Name == b.Name })
				}) {
					ties++
				}
				continue
			}
			if !reflect.DeepEqual(order(p), order(first)) || p.Amount != nil && !reflect.DeepEqual(parts(p), parts(first)) || p.Rest != first.Rest || p.Stamp != first.Stamp {
				t.Fatalf("read in another order it is\n%+v\nand before it was\n%+v", p, first)
			}
		}
	}
	if ties < 30 {
		t.Errorf("only %d households had places that are alike", ties)
	}
}

// Taking a share back returns every record to what it was (#340).
func TestUndoOfAShareReturnsEveryRecord(t *testing.T) {
	random := rand.New(rand.NewPCG(572, 1))
	shared := 0
	for range 100 {
		goals := []domain.Goal{wish("trip", usd(1+random.Int64N(200_000))), wish("roof", usd(1+random.Int64N(900_000)))}
		if random.Int64N(2) == 0 {
			goals[0].Allocations = []domain.GoalAllocation{{AccountID: "checking", Amount: usd(1 + random.Int64N(5_000))}}
		}
		h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(100_000+random.Int64N(900_000))), holds("saver", domain.TypeSavings, usd(0), earns(4)),
			owes("visa", usd(-1-random.Int64N(300_000)), 22)}, goals...)
		h.rule(t, func(r *Rules) { r.Split = []Split{Each, Order}[random.Int64N(2)] })
		ask := Ask{Amount: some(1 + random.Int64N(400_000))}
		p := h.plan(t, ask)
		if !p.CanShare {
			continue
		}
		type records struct {
			accounts []domain.Account
			goals    []domain.Goal
			waiting  []domain.Earmark
			entries  []domain.Transaction
		}
		all := func() records {
			return records{kerneltest.All(t, h.Fixture, kernel.Accounts), kerneltest.All(t, h.Fixture, kernel.Goals), kerneltest.All(t, h.Fixture, kernel.Earmarks), kerneltest.All(t, h.Fixture, kernel.Transactions)}
		}
		before := all()
		receipt, err := h.Share(t.Context(), Share{ID: "s", Ask: ask, Stamp: p.Stamp})
		ok(t, err)
		if reflect.DeepEqual(all(), before) {
			t.Fatalf("sharing %v changed nothing: %v", ask.Amount, parts(p))
		}
		_, err = h.Undo(t.Context(), receipt)
		ok(t, err)
		if after := all(); !reflect.DeepEqual(after, before) {
			t.Fatalf("after Undo of %v there is\n%+v\nand before there was\n%+v", ask.Amount, after, before)
		}
		shared++
	}
	if shared < 50 {
		t.Errorf("only %d of 100 households shared something out", shared)
	}
}
