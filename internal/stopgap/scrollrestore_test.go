// SPDX-License-Identifier: MIT

package stopgap

import (
	"testing"
	"time"
)

type fakeScrollEnv struct {
	now          time.Time
	key          string
	maxY         float64
	reads        int
	frames       int
	cancels      int
	applied      [][2]float64
	pendingFrame func()
	r            *scrollRestorer
}

func newFakeScrollEnv() *fakeScrollEnv {
	e := &fakeScrollEnv{now: time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC), key: "/categories"}
	e.r = &scrollRestorer{
		now:        func() time.Time { return e.now },
		currentKey: func() string { return e.key },
		readMaxY: func() (float64, bool) {
			e.reads++
			return e.maxY, true
		},
		applyScroll: func(x, y float64) { e.applied = append(e.applied, [2]float64{x, y}) },
		scheduleFrame: func(fn func()) {
			e.frames++
			e.pendingFrame = fn
		},
		cancelFrame: func() {
			e.cancels++
			e.pendingFrame = nil
		},
	}
	return e
}

func (e *fakeScrollEnv) tick(d time.Duration) {
	e.now = e.now.Add(d)
	fn := e.pendingFrame
	e.pendingFrame = nil
	if fn != nil {
		fn()
	}
}

func TestScrollRestoreZeroLooksWhenNothingPending(t *testing.T) {
	e := newFakeScrollEnv()
	for range 10 {
		e.r.trackRoute()
		e.r.requestCheck()
	}
	if e.reads != 0 || e.frames != 0 || len(e.applied) != 0 {
		t.Fatalf("got reads=%d frames=%d applied=%v, want all zero", e.reads, e.frames, e.applied)
	}
}

func TestScrollRestoreAtMostOneLookPerFrame(t *testing.T) {
	e := newFakeScrollEnv()
	e.maxY = 100
	if !e.r.onScrollTo(0, 500) {
		t.Fatal("expected clamped scrollTo to be captured")
	}
	if e.reads != 1 || e.frames != 1 {
		t.Fatalf("after capture: reads=%d frames=%d, want 1 and 1", e.reads, e.frames)
	}
	// Multiple triggers inside the same frame must not read layout or schedule extra frames.
	for range 10 {
		e.r.requestCheck()
	}
	if e.reads != 1 || e.frames != 1 {
		t.Fatalf("within same frame: reads=%d frames=%d, want 1 and 1", e.reads, e.frames)
	}
	e.tick(16 * time.Millisecond)
	if e.reads != 2 || e.frames != 2 {
		t.Fatalf("after 1 frame: reads=%d frames=%d, want 2 and 2", e.reads, e.frames)
	}
}

func TestScrollRestoreStopsAfterShortTime(t *testing.T) {
	e := newFakeScrollEnv()
	e.maxY = 100
	e.r.onScrollTo(0, 500)
	for range 200 {
		if e.pendingFrame == nil {
			break
		}
		e.tick(25 * time.Millisecond)
	}
	if e.pendingFrame != nil {
		t.Fatal("expected restore loop to stop after maxRestoreDuration")
	}
	if e.reads > 42 {
		t.Fatalf("too many layout reads before timeout: %d", e.reads)
	}
	if len(e.applied) != 0 {
		t.Fatalf("expected no scroll applied, got %v", e.applied)
	}
	before := e.reads
	e.r.requestCheck()
	if e.reads != before || e.pendingFrame != nil {
		t.Fatal("stopped restorer must not resume")
	}
}

func TestScrollRestoreStopsAtMaxLooksOnHighRefresh(t *testing.T) {
	e := newFakeScrollEnv()
	e.maxY = 100
	e.r.onScrollTo(0, 500)
	for range 200 {
		if e.pendingFrame == nil {
			break
		}
		e.tick(4 * time.Millisecond)
	}
	if e.pendingFrame != nil {
		t.Fatal("expected restore loop to stop at maxRestoreLooks")
	}
	// 1 initial capture read + maxRestoreLooks frame reads.
	if e.reads != 1+maxRestoreLooks {
		t.Fatalf("reads=%d, want %d", e.reads, 1+maxRestoreLooks)
	}
}

func TestScrollRestoreCancelsOnUserScrollOrRouteChange(t *testing.T) {
	e := newFakeScrollEnv()
	e.maxY = 100
	e.r.onScrollTo(0, 500)
	e.r.onUserScroll()
	if e.pendingFrame != nil || e.cancels != 1 {
		t.Fatalf("user scroll did not cancel pending frame: pending=%v cancels=%d", e.pendingFrame != nil, e.cancels)
	}
	e.maxY = 800
	e.r.requestCheck()
	if e.reads != 1 || len(e.applied) != 0 {
		t.Fatalf("cancelled restorer kept working: reads=%d applied=%v", e.reads, e.applied)
	}

	e2 := newFakeScrollEnv()
	e2.maxY = 100
	e2.r.onScrollTo(0, 500)
	e2.key = "/about"
	e2.r.trackRoute()
	if e2.pendingFrame != nil || e2.cancels != 1 {
		t.Fatalf("route change did not cancel pending frame: pending=%v cancels=%d", e2.pendingFrame != nil, e2.cancels)
	}
}

func TestScrollRestoreReplaysOnceTallEnough(t *testing.T) {
	e := newFakeScrollEnv()
	e.maxY = 100
	e.r.onScrollTo(12, 500)
	e.tick(16 * time.Millisecond)
	if len(e.applied) != 0 {
		t.Fatalf("replayed too early: %v", e.applied)
	}
	e.maxY = 500
	e.tick(16 * time.Millisecond)
	if len(e.applied) != 1 || e.applied[0] != [2]float64{12, 500} {
		t.Fatalf("applied=%v, want [[12 500]]", e.applied)
	}
	if e.pendingFrame != nil {
		t.Fatal("expected frame to stop after replay")
	}
	readsAfter := e.reads
	e.r.requestCheck()
	e.r.trackRoute()
	if e.reads != readsAfter {
		t.Fatalf("reads increased after replay: %d -> %d", readsAfter, e.reads)
	}
}
