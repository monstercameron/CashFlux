// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// "Previous month" stands below the answer in a wide window. On Budgets it went up by 106 px at the first press,
// because the sentence about November is shorter, and the second press met something else.
func TestTheAnswerKeepsItsRoomForTheSwitchBelowIt(t *testing.T) {
	ctx, owner := rx.NewRootContext(context.Background())
	defer owner.Dispose()
	now := rx.NewEqual(Opening{Pending: true}, nil)
	l := newAnswerRoom(ctx, now.Get)
	room := func(when string, want float64) {
		t.Helper()
		if got := l.room.Peek(); got != want {
			t.Errorf("%s the answer keeps %v px, want %v", when, got, want)
		}
	}
	l.measured(700, 200)
	now.Set(Opening{})
	room("after the room for the first one", 0)
	l.measured(700, 151)
	now.Set(Opening{Notes: 1})
	room("in the next month", 151)
	l.measured(700, 151)
	now.Set(Opening{Pending: true})
	now.Set(Opening{})
	room("two months on", 151)
	l.measured(700, 180)
	now.Set(Opening{Notes: 1})
	room("after a longer one", 180)
	l.measured(500, 240)
	room("in a narrower window", 0)
}

// Budgets has no answer for a moment on the way from a month to the year. The switch between them went up by 109 px and
// came down again under the pointer that had pressed it.
func TestTheRoomStaysWhenThereIsNoAnswerForAMoment(t *testing.T) {
	now, room := rx.NewEqual(Opening{Answer: []Sentence{{}}}, nil), rx.New(0.0)
	shown := func() bool { return leadShown(now.Get, room.Get)(rx.Untracked()) }
	if !shown() {
		t.Error("an answer is not shown")
	}
	now.Set(Opening{})
	if shown() {
		t.Error("a page without an answer keeps an empty part")
	}
	room.Set(151)
	if !shown() {
		t.Error("the room went with the answer")
	}
}
