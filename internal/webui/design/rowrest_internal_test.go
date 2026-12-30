// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"maps"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// TestRowsLeaveTheBrowserToSomebodyWhoTaps follows the rows of a long list that nobody looks at. They come by
// themselves, one at a time. After a tap or a key they wait, though not for ever, and none of that holds
// up somebody who scrolls to them or searches the page.
func TestRowsLeaveTheBrowserToSomebodyWhoTaps(t *testing.T) {
	const initial, step = 4, 2
	pace := rowMountPace
	defer func() { rowMountPace = pace }()
	rowMountPace = mountPace{initial: initial, step: step, delay: time.Millisecond, idleDelay: 1500 * time.Millisecond}
	browser := giveTurn
	defer func() { giveTurn = browser }()
	giveTurn = func(context.Context) error { return nil }
	rows := make([]Row, 40)
	for i := range rows {
		rows[i] = Row{ID: strconv.Itoa(i), Title: "Row " + strconv.Itoa(i)}
	}
	const between = 16 * time.Millisecond // two steps that nobody waits for
	list := func(t *testing.T, follow func(m *rowMount, mounted func() int)) {
		synctest.Test(t, func(t *testing.T) {
			base, owner := rx.NewRootContext(context.Background())
			defer owner.Dispose()
			limit := &rowLimit{RowsOpts: RowsOpts{Rows: rx.Const(rows)}, whole: rx.NewEqual(map[string]bool{}, maps.Equal[map[string]bool]), list: &h.ElRef{}}
			limit.mount = newRowMount(base, limit)
			follow(limit.mount, func() int { synctest.Wait(); return len(limit.mount.flat.Peek()) })
		})
	}

	t.Run("somebody goes back to a place below", func(t *testing.T) {
		var draw func()
		browser := onReturn
		defer func() { onReturn = browser }()
		onReturn = func(_ context.Context, now func()) { draw = now }
		list(t, func(m *rowMount, mounted func() int) {
			draw()
			if got := mounted(); got != len(rows) {
				t.Errorf("%d of %d rows are there for the place to go back to", got, len(rows))
			}
		})
	})
	t.Run("nobody touches anything", func(t *testing.T) {
		list(t, func(m *rowMount, mounted func() int) {
			time.Sleep(1499 * time.Millisecond)
			if got := mounted(); got != initial {
				t.Fatalf("%d rows before the page is at rest, want %d", got, initial)
			}
			last := initial
			for range 100 {
				time.Sleep(between)
				now := mounted()
				if now-last > 1 {
					t.Fatalf("%d rows at once, want one: a tap waits for all of them", now-last)
				}
				last = now
			}
			if last != len(rows) {
				t.Errorf("only %d of %d rows came by themselves", last, len(rows))
			}
		})
	})
	t.Run("a tap", func(t *testing.T) {
		list(t, func(m *rowMount, mounted func() int) {
			time.Sleep(1510 * time.Millisecond)
			before := mounted()
			m.touched.touch()
			time.Sleep(restTime - time.Millisecond)
			if got := mounted(); got != before {
				t.Errorf("%d more rows within %s of the tap, want none", got-before, restTime)
			}
			time.Sleep(time.Second)
			if got := mounted(); got != len(rows) {
				t.Errorf("%d rows a while after the tap, want all %d", got, len(rows))
			}
		})
	})
	t.Run("a tap before the page is at rest", func(t *testing.T) {
		list(t, func(m *rowMount, mounted func() int) {
			time.Sleep(1400 * time.Millisecond)
			m.touched.touch()
			time.Sleep(restTime - time.Millisecond)
			if got := mounted(); got != initial {
				t.Errorf("%d rows within %s of the tap, want still %d", got, restTime, initial)
			}
		})
	})
	t.Run("somebody goes on typing", func(t *testing.T) {
		list(t, func(m *rowMount, mounted func() int) {
			time.Sleep(1510 * time.Millisecond)
			before := mounted()
			for range 60 {
				m.touched.touch()
				time.Sleep(100 * time.Millisecond)
			}
			if got := mounted(); got <= before {
				t.Error("no row came in six seconds of typing")
			} else if got > before+2 {
				t.Errorf("%d rows came while somebody typed, want a slice now and then", got-before)
			}
		})
	})
	t.Run("somebody scrolls to them right after a tap", func(t *testing.T) {
		list(t, func(m *rowMount, mounted func() int) {
			time.Sleep(100 * time.Millisecond)
			m.touched.touch()
			m.setNear(true)
			time.Sleep(100 * time.Millisecond)
			if got := mounted(); got != len(rows) {
				t.Errorf("%d rows after scrolling to them, want all %d", got, len(rows))
			}
		})
	})
	t.Run("the search of the browser", func(t *testing.T) {
		list(t, func(m *rowMount, mounted func() int) {
			m.touched.touch() // the key that opens it
			m.expandAll()
			if got := mounted(); got != len(rows) {
				t.Errorf("%d rows to search in, want all %d", got, len(rows))
			}
		})
	})
	t.Run("stop cancels pending rest timers", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			resumed := false
			r := restAfterTouch{resume: func() { resumed = true }, slice: func() { resumed = true }}
			r.touch()
			if !r.resting() {
				t.Fatal("expected resting after touch")
			}
			r.stop()
			if r.resting() {
				t.Fatal("expected not resting after stop")
			}
			time.Sleep(longestRest + time.Second)
			synctest.Wait()
			if resumed {
				t.Fatal("stopped rest timer still fired")
			}
		})
	})
	t.Run("in-flight quiet timer after stop does not panic or resume", func(t *testing.T) {
		resumed, sliced := false, false
		r := restAfterTouch{resume: func() { resumed = true }, slice: func() { sliced = true }}
		r.touch()
		oldGen := r.gen
		r.stop()
		// Simulate quiet and latest timer callbacks already queued on r.mu when stop() ran.
		r.end(oldGen)
		r.between(oldGen)
		if resumed || sliced {
			t.Fatalf("stale callbacks ran after stop: resumed=%v sliced=%v", resumed, sliced)
		}
		// A stale callback from an earlier generation must not cancel a newer touch().
		r.touch()
		defer r.stop()
		r.end(oldGen)
		r.between(oldGen)
		if !r.resting() || resumed || sliced {
			t.Fatalf("stale callbacks disrupted new rest: resting=%v resumed=%v sliced=%v", r.resting(), resumed, sliced)
		}
	})
}
