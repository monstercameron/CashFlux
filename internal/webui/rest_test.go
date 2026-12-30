// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"bytes"
	"context"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// rest knows when a window is at rest: nothing loads and everything is drawn. How long that takes depends on
// the computer, so no number of quiet moments says it.
type rest struct {
	ctx     context.Context
	running *design.Runtime
	turn    *rx.Signal[uint64]
	// by is the goroutine that drew the last turn, or nil until one has.
	by atomic.Pointer[string]
}

// newRest watches the window of ctx, which has its Runtime already.
func newRest(ctx context.Context) *rest {
	r := &rest{ctx: ctx, running: design.Use(ctx), turn: rx.New(uint64(0))}
	rx.WatchSync(ctx, func(t *rx.Track) {
		r.turn.Get(t)
		r.by.Store(thisGoroutine())
	})
	return r
}

// drawn reports that nothing is left to draw. Only one goroutine draws at a time, and it goes on until nothing
// is left. When this one can draw a turn at once, no other one was drawing or about to. While a turn waits for
// another goroutine there is no new one, or that one would never be done.
func (r *rest) drawn(dom *testkit.TestDOM) bool {
	if r.by.Swap(nil) != nil {
		r.turn.Update(func(n uint64) uint64 { return n + 1 })
	}
	dom.Flush()
	by := r.by.Load()
	return by != nil && *by == *thisGoroutine()
}

func thisGoroutine() *string {
	var stack [64]byte
	name, _, _ := bytes.Cut(stack[:runtime.Stack(stack[:], false)], []byte(" ["))
	out := string(name)
	return &out
}

// longestRest is far more than a page needs, also on a computer that does much else.
const longestRest = 5 * time.Minute

// wait returns when the window is at rest.
func (r *rest) wait(tb testing.TB, dom *testkit.TestDOM) {
	tb.Helper()
	busy := func() bool {
		return r.running.ReadsPending() || !r.drawn(dom) || r.running.ReadsPending() ||
			len(dom.QueryAll(`[aria-busy="true"]`)) > 0 || len(dom.QueryAll(`[data-row-room]`)) > 0
	}
	last, same := "", 0
	for start := time.Now(); time.Since(start) < longestRest; {
		if busy() {
			same = 0
			time.Sleep(time.Millisecond)
			continue
		}
		// A command that somebody just gave can be about to begin.
		if now := dom.Text(); now != last {
			last, same = now, 0
		} else if same++; same > 2 {
			return
		}
		runtime.Gosched()
	}
	tb.Fatalf("the page is not at rest after %s (loading: %t, drawn: %t)", longestRest, r.running.ReadsPending(), r.drawn(dom))
}

// While another goroutine draws, a window is not at rest. testkit waits two seconds for it, and shows half a page
// after that.
func TestAWindowThatIsBeingDrawnIsNotAtRest(t *testing.T) {
	c := newLived(t, livedBooks(), dayOf(2026, 3, 18))
	s := c.open(t, "/", "en")
	if !s.rest.drawn(s.TestDOM) {
		t.Fatal("the window is at rest, and does not say so")
	}
	begun, goOn, over, part := make(chan struct{}), make(chan struct{}), make(chan struct{}), rx.New(false)
	rx.WatchSync(s.rest.ctx, func(t *rx.Track) {
		if part.Get(t) { // a slow part of a page
			close(begun)
			<-goOn
		}
	})
	go func() {
		defer close(over)
		part.Set(true)
	}()
	<-begun
	if s.rest.drawn(s.TestDOM) {
		t.Error("another goroutine draws, and the window says that it is at rest")
	}
	close(goOn)
	<-over
	if s.settle(); !s.rest.drawn(s.TestDOM) {
		t.Error("the other goroutine is done, and the window is not at rest")
	}
}
