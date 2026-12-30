// SPDX-License-Identifier: MIT

package domain

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

// What left a goal is added up by month once there is a lot of it. The latest month stays as it is.
func TestRecordMoveAddsUpMonthsThatAreOver(t *testing.T) {
	day := func(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }
	goal := Goal{}
	record := func(month time.Month, d int, kind GoalMoveKind, amount int64) {
		before := len(goal.Moves)
		next := goal.RecordMove(GoalMove{ID: "id", Kind: kind, Day: day(month, d), AccountID: "savings", Amount: money.New(amount, "USD"), TransactionID: "txn", Payee: "shop"})
		if len(goal.Moves) != before {
			t.Fatal("the goal passed in was changed")
		}
		goal = next
	}
	record(1-40, 3, GoalMoveOut, 7) // more than two years before the others
	for i := range 90 {
		record(5, i%28+1, GoalMoveSpent, 10)
		record(5, i%20+1, GoalMoveBack, 1)
	}
	for i := range 250 {
		record(6, i%28+1, GoalMoveSpent, 100)
	}
	sums, count := map[time.Month]map[GoalMoveKind]int64{5: {}, 6: {}}, map[time.Month]int{}
	for _, m := range goal.Moves {
		if m.Day.Year() < 2026 {
			t.Errorf("%v is still there", m)
			continue
		}
		sums[m.Day.Month()][m.Kind] += m.Amount.Amount
		count[m.Day.Month()]++
	}
	if sums[5][GoalMoveSpent] != 900 || sums[5][GoalMoveBack] != 90 || count[5] != 2 {
		t.Errorf("May has %v in %d moves", sums[5], count[5])
	}
	if sums[6][GoalMoveSpent] != 25000 || count[6] != 250 {
		t.Errorf("June has %v in %d moves", sums[6], count[6])
	}
	if first := goal.Moves[0]; first.TransactionID != "" || first.ID != "" || !first.Day.Equal(day(5, 28)) {
		t.Errorf("the sum of May is %+v", first)
	}
}
