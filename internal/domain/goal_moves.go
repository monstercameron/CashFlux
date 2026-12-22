// SPDX-License-Identifier: MIT

package domain

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

// GoalMove is money that left a goal, came back to it, or was found to be in an account. What was
// set aside is a GoalContribution.
type GoalMove struct {
	// ID names the request, so that sending it twice counts once. It is empty for what followed
	// from a purchase.
	ID   string       `json:"id,omitempty"`
	Kind GoalMoveKind `json:"kind"`
	// Day is midnight UTC.
	Day time.Time `json:"day"`
	// AccountID is the place it left, came back to or was found in. It is empty for money that is
	// not tied to an account.
	AccountID string `json:"accountId,omitempty"`
	// Amount is above zero and in the currency of that place.
	Amount money.Money `json:"amount"`
	// TransactionID and Payee belong to purchases. The payee is kept because the transaction may be
	// deleted.
	TransactionID string `json:"txnId,omitempty"`
	Payee         string `json:"payee,omitempty"`
}

// GoalMoveKind says why money moved.
type GoalMoveKind string

// The kinds of moves.
const (
	// GoalMoveOut is money a person made free again.
	GoalMoveOut GoalMoveKind = "out"
	// GoalMoveSpent is what a purchase took, GoalMoveBack what came back when it was deleted or
	// changed.
	GoalMoveSpent GoalMoveKind = "spent"
	GoalMoveBack  GoalMoveKind = "back"
	// GoalMoveLocated is money that was not tied to an account until a person said where it is. The
	// goal has as much as before.
	GoalMoveLocated GoalMoveKind = "located"
)

// MaxGoalMoves is how many moves a goal remembers.
const MaxGoalMoves = 200

// RecordMove returns the goal with one more move. The oldest is forgotten when there are too many.
func (g Goal) RecordMove(m GoalMove) Goal {
	g.Moves = append(slices.Clone(g.Moves), m)
	if more := len(g.Moves) - MaxGoalMoves; more > 0 {
		g.Moves = g.Moves[more:]
	}
	return g
}

// GoalPause is a time in which a goal did not ask for money: From is its first day and Until the
// first one on which it asked again. Both are midnight UTC.
type GoalPause struct {
	From  time.Time `json:"from"`
	Until time.Time `json:"until"`
}

// MaxGoalPauses is how many pauses a goal remembers.
const MaxGoalPauses = 24

// WaitUntil returns the goal paused from a day until another one. A pause that still runs is
// replaced from that day on, so that two never overlap.
func (g Goal) WaitUntil(from, until time.Time) Goal {
	g = g.StopWaiting(from)
	g.PausedUntil = until
	g.Pauses = append(slices.Clone(g.Pauses), GoalPause{From: from, Until: until})
	if more := len(g.Pauses) - MaxGoalPauses; more > 0 {
		g.Pauses = g.Pauses[more:]
	}
	return g
}

// StopWaiting returns the goal as it asks for money again from a day on.
func (g Goal) StopWaiting(day time.Time) Goal {
	g.PausedUntil = time.Time{}
	var kept []GoalPause
	for _, p := range g.Pauses {
		if p.Until.After(day) {
			p.Until = day
		}
		if p.From.Before(p.Until) {
			kept = append(kept, p)
		}
	}
	g.Pauses = kept
	return g
}
