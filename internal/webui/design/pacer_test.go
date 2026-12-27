// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// TestAPacerWaitsForTheBrowser shows that a step comes after its delay and a turn of the browser, once
// however often it was asked for, and not at all when it was stopped or left before, also during the turn.
func TestAPacerWaitsForTheBrowser(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const delay, turn = 16 * time.Millisecond, 5 * time.Millisecond
		browser := giveTurn
		defer func() { giveTurn = browser }()
		giveTurn = func(context.Context) error { time.Sleep(turn); return nil }

		var steps atomic.Int32
		var p pacer
		plan := func(ctx context.Context) { p.after(ctx, delay, func() { steps.Add(1) }) }
		after := func(what string, wait time.Duration, want int32) {
			t.Helper()
			time.Sleep(wait)
			synctest.Wait()
			if got := steps.Load(); got != want {
				t.Fatalf("%s: %d steps, want %d", what, got, want)
			}
		}
		plan(t.Context())
		plan(t.Context())
		after("in the turn", delay, 0)
		plan(t.Context())
		after("after the turn", turn, 1)
		after("later", time.Second, 1)

		plan(t.Context())
		p.stop()
		after("stopped before the turn", time.Second, 1)
		plan(t.Context())
		after("in the turn", delay, 1)
		p.stop()
		plan(t.Context()) // it counts from here, and the one before does not come as well
		after("stopped in the turn", turn, 1)
		after("the new one", delay, 2)
		after("later", time.Second, 2)

		ctx, leave := context.WithCancel(t.Context())
		plan(ctx)
		time.Sleep(delay)
		leave()
		after("left in the turn", time.Second, 2)
		plan(ctx)
		after("planned after leaving", time.Second, 2)
	})
}
