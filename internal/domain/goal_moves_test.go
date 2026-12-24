// SPDX-License-Identifier: MIT

package domain

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestRecordMoveKeepsTheLatest(t *testing.T) {
	goal := Goal{}
	for i := range MaxGoalMoves + 3 {
		before := goal
		goal = goal.RecordMove(GoalMove{Kind: GoalMoveOut, Amount: money.New(int64(i), "USD")})
		if len(before.Moves) > 0 && before.Moves[len(before.Moves)-1].Amount.Amount != int64(i-1) {
			t.Fatal("the goal passed in was changed")
		}
	}
	if len(goal.Moves) != MaxGoalMoves || goal.Moves[0].Amount.Amount != 3 {
		t.Errorf("kept %d, the first is %v", len(goal.Moves), goal.Moves[0].Amount)
	}
}
