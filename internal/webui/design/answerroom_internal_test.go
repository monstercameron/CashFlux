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
