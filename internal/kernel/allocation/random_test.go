// SPDX-License-Identifier: MIT

package allocation

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The places come in the same order and get the same, in whatever order they were entered, also where
// they have equal points. home.plan checks that no place gets more than it can take and that the parts
// and the rest are the amount. Undo brings everything back.
func TestTheSamePlacesComeInTheSameOrder(t *testing.T) {
	ties, shared := 0, 0
	for round := range uint64(60) {
		dice := rand.New(rand.NewPCG(340, round))
		pick := func(values ...int64) int64 { return values[dice.IntN(len(values))] }
		// Few different values, so that many places are alike.
		accounts := []domain.Account{holds("checking", domain.TypeChecking, usd(pick(80_000, 500_000)))}
		for i := range dice.IntN(4) {
			accounts = append(accounts, owes(fmt.Sprint("card", i), usd(-pick(2_000, 30_000)), []float64{8, 20, 20}[dice.IntN(3)]))
		}
		for i := range dice.IntN(3) {
			accounts = append(accounts, holds(fmt.Sprint("saver", i), domain.TypeSavings, money.New(0, []string{"USD", "EUR"}[dice.IntN(2)]), earns(4)))
		}
		var goals []domain.Goal
		for i := range dice.IntN(4) {
			goals = append(goals, wish(fmt.Sprint("goal", i), usd(pick(5_000, 5_000, 70_001))))
		}
		mix := []string{MixBalanced, MixReturns, MixSafety, MixDebt, MixGoals, MixPlan}[dice.IntN(6)]
		ask := Ask{Amount: some(1 + dice.Int64N(60_000))}
		var first Plan
		for turn := range 3 {
			h := household(t, accounts, goals...)
			h.rule(t, func(r *Rules) { r.MixID = mix })
			p := h.plan(t, ask)
			if turn == 0 {
				first = p
				for i := 1; i < len(p.Places); i++ {
					if p.Places[i].Score == p.Places[i-1].Score {
						ties++
					}
				}
			} else if !reflect.DeepEqual(order(p), order(first)) || !reflect.DeepEqual(parts(p), parts(first)) || p.Rest != first.Rest {
				t.Errorf("round %d: entered in another order the places are %v %v, not %v %v", round, order(p), parts(p), order(first), parts(first))
			}
			if turn == 2 && p.CanShare {
				shared++
				before := h.Store.Dump()
				receipt := h.share(t, "s", ask)
				if _, err := h.Undo(t.Context(), receipt); err != nil {
					t.Fatal(err)
				}
				same(t, fmt.Sprint("round ", round, ", after undo"), h.Store.Dump(), before)
			}
			dice.Shuffle(len(accounts), func(i, j int) { accounts[i], accounts[j] = accounts[j], accounts[i] })
			dice.Shuffle(len(goals), func(i, j int) { goals[i], goals[j] = goals[j], goals[i] })
		}
	}
	if ties < 20 || shared < 20 {
		t.Errorf("only %d ties, and shared %d times", ties, shared)
	}
}
