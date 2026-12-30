// SPDX-License-Identifier: MIT

package goals

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Sixty small amounts in one month are as much as one large one. From the fifty-first on, the first of them
// used to be left out of what was set aside this month, and the goal asked for them again.
func TestAGoalDoesNotAskAgainAfterSixtyEntriesInAMonth(t *testing.T) {
	june := on(2026, 6, 30) // $300 a month
	f, area := household(t, inSavings(wish("many", june), 1), inSavings(wish("once", june), 2))
	for i := range 60 {
		_, err := area.SetAside(t.Context(), SetAside{ID: fmt.Sprint("part-", i), GoalID: "many", AccountID: "savings", Amount: some(500)})
		ok(t, err)
	}
	_, err := area.SetAside(t.Context(), SetAside{ID: "all", GoalID: "once", AccountID: "savings", Amount: some(30000)})
	ok(t, err)
	many, err := area.Goal(t.Context(), "many")
	ok(t, err)
	once, err := area.Goal(t.Context(), "once")
	ok(t, err)
	if many.Reading.Kind != ReadsDone || *many.Monthly != usd(30000) || *many.Have != usd(30000) {
		t.Errorf("after 60 entries: %+v of %v a month, has %v", many.Reading, many.Monthly, many.Have)
	}
	same(t, "the reading", many.Reading, once.Reading)
	same(t, "the past", many.Past, once.Past)
	// Every one of them can still be taken back, and is counted once when it is sent again.
	first := SetAside{ID: "part-0", GoalID: "many", AccountID: "savings", Amount: some(500)}
	if receipt, err := area.SetAside(t.Context(), first); err != nil || receipt.Changed() {
		t.Errorf("sent again: %v, changed %t", err, receipt.Changed())
	}
	_, err = area.TakeBack(t.Context(), "many", "part-0")
	ok(t, err)
	if goal := stored(t, f, "many"); len(goal.Contributions) != 59 {
		t.Errorf("%d entries are left", len(goal.Contributions))
	}
}

// What the pages say does not depend on how a goal writes its entries down: here one goal has them all, and
// the other adds up older months.
func TestNothingDependsOnHowManyEntriesAreKept(t *testing.T) {
	random := rand.New(rand.NewPCG(16, 3))
	for round := range 25 {
		whole := wish("goal", on(2027, 1, 31))
		whole.CreatedAt = on(2025, 10, 1)
		whole.Contributions = []domain.GoalContribution{{ID: "start", At: on(2025, 10, 1), Amount: usd(30000 + random.Int64N(9000)), Opening: true}}
		whole.CurrentAmount = whole.Contributions[0].Amount
		kept := whole
		for i := range 800 {
			day := on(2025, 10, 1).AddDate(0, 0, min(i*random.IntN(3)/2, 168)) // until March 18, 2026
			amount := money.New(1+random.Int64N(120), []string{"USD", "EUR"}[random.IntN(8)/7])
			if random.IntN(2) > 0 {
				entry := domain.GoalContribution{ID: fmt.Sprint(i), At: day, Amount: amount}
				whole.Contributions = append(whole.Contributions, entry)
				var err error
				kept, err = kept.RecordContributionChecked(entry)
				ok(t, err)
			} else {
				move := domain.GoalMove{ID: fmt.Sprint(i), Day: day, Amount: amount, Kind: []domain.GoalMoveKind{domain.GoalMoveOut, domain.GoalMoveSpent, domain.GoalMoveBack}[random.IntN(3)]}
				whole.Moves = append(whole.Moves, move)
				kept = kept.RecordMove(move)
			}
			if amount.Currency == "USD" {
				whole.CurrentAmount.Amount += random.Int64N(20)
			}
		}
		kept.CurrentAmount = whole.CurrentAmount
		answers := [2]Goal{}
		var plans [2]goalplan.Goal
		for i, goal := range []domain.Goal{whole, kept} {
			f, area := household(t, goal)
			_, err := do(t, f, func(tx *kernel.Tx) error {
				settings, err := kernel.Settings(tx)
				if err != nil {
					return err
				}
				settings.FXRates = currency.Quotes(map[string]float64{"EUR": 1.25})
				return kernel.PutSettings(tx, settings)
			})
			ok(t, err)
			answers[i], err = area.Goal(t.Context(), "goal")
			ok(t, err)
			in, err := ask(t.Context(), area, func(in look) (look, error) { return in, nil })
			ok(t, err)
			plans[i], _ = in.Goal("goal")
		}
		if round == 0 && (len(kept.Contributions) >= len(whole.Contributions) || len(kept.Moves) >= len(whole.Moves)) {
			t.Fatal("no entries were added up, which says nothing")
		}
		same(t, "the part", answers[1].Monthly, answers[0].Monthly)
		same(t, "set aside and needed", [2]money.Money{plans[1].Aside, plans[1].Needs}, [2]money.Money{plans[0].Aside, plans[0].Needs})
		same(t, "after purchases", [2]any{answers[1].Later, answers[1].Used}, [2]any{answers[0].Later, answers[0].Used})
		same(t, "the past", answers[1].Past, answers[0].Past)
		same(t, "months met", [2]int{answers[1].MonthsMet, answers[1].Months}, [2]int{answers[0].MonthsMet, answers[0].Months})
		if t.Failed() {
			t.Fatalf("round %d", round)
		}
	}
}

// Earlier versions added up entries of a month that was not over. They count for that month too.
func TestEntriesThatWereAddedUpTooEarlyCount(t *testing.T) {
	goal := wish("goal", on(2026, 6, 30))
	goal.CurrentAmount = usd(30000)
	goal.ContributionHistory = []domain.GoalMonthTotal{{Month: "2026-03", Amount: usd(10000), Count: 10}}
	goal.Contributions = []domain.GoalContribution{{ID: "rest", At: on(2026, 3, 9).Add(time.Hour), Amount: usd(20000)}}
	_, area := household(t, goal)
	got, err := area.Goal(t.Context(), "goal")
	ok(t, err)
	if got.Reading.Kind != ReadsDone || *got.Monthly != usd(30000) {
		t.Errorf("it reads %+v with %v a month", got.Reading, got.Monthly)
	}
}
