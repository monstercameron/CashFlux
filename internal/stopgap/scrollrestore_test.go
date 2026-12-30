// SPDX-License-Identifier: MIT

package stopgap

import (
	"context"
	"testing"
	"time"
)

type fakeScrollEnv struct {
	now          time.Time
	key          string
	maxY, y      float64
	filling      bool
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
		readY:     func() float64 { return e.y },
		isFilling: func() bool { return e.filling },
		applyScroll: func(x, y float64) {
			e.y = y
			e.applied = append(e.applied, [2]float64{x, y})
		},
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

// TestScrollRestoreWorksSameOn120HzScreen pins R7-13-3: high-refresh displays must wait for the
// same wall-clock duration as 60 Hz instead of giving up early after 60 frames.
func TestScrollRestoreWorksSameOn120HzScreen(t *testing.T) {
	e := newFakeScrollEnv()
	e.maxY = 100
	e.r.onScrollTo(0, 500)
	// 80 frames at 120 Hz (~640 ms) is past the old 60-look cap, yet within 1 second.
	for range 80 {
		e.tick(8 * time.Millisecond)
	}
	if e.pendingFrame == nil {
		t.Fatal("120 Hz screen gave up before maxRestoreDuration")
	}
	e.maxY = 600
	e.tick(8 * time.Millisecond)
	if len(e.applied) != 1 || e.applied[0] != [2]float64{0, 500} {
		t.Fatalf("applied=%v, want [[0 500]]", e.applied)
	}

	// Still stops after maxRestoreDuration at 120 Hz when the page never grows.
	e2 := newFakeScrollEnv()
	e2.maxY = 100
	e2.r.onScrollTo(0, 500)
	for range 200 {
		if e2.pendingFrame == nil {
			break
		}
		e2.tick(8 * time.Millisecond)
	}
	if e2.pendingFrame != nil {
		t.Fatal("120 Hz screen did not stop after maxRestoreDuration")
	}
}

// TestScrollRestoreWaitsWhilePageIsFilling pins R7-13-3: a page that is already tall enough via
// placeholder spacers must not be scrolled until progressive mounting finishes.
func TestScrollRestoreWaitsWhilePageIsFilling(t *testing.T) {
	e := newFakeScrollEnv()
	e.maxY = 3200
	e.filling = true
	if !e.r.onScrollTo(0, 2818) {
		t.Fatal("expected scrollTo to be held while page is filling")
	}
	for range 10 {
		e.tick(16 * time.Millisecond)
	}
	if len(e.applied) != 0 {
		t.Fatalf("scrolled before filling finished: %v", e.applied)
	}
	e.filling = false
	e.tick(16 * time.Millisecond)
	if len(e.applied) != 1 || e.applied[0] != [2]float64{0, 2818} {
		t.Fatalf("applied=%v, want [[0 2818]]", e.applied)
	}
}

// TestScrollRestoreWaitsForSlowLoad pins R7-13-3 and R7-specialist-9-9: a page that takes over 2s
// to load data still restores its scroll position once the data arrives.
func TestScrollRestoreWaitsForSlowLoad(t *testing.T) {
	e := newFakeScrollEnv()
	e.maxY = 0
	e.filling = true
	e.r.onScrollTo(0, 1481)
	// Stay loading for 2.5 seconds (156 frames at 60 Hz).
	for range 156 {
		e.tick(16 * time.Millisecond)
	}
	if e.pendingFrame == nil {
		t.Fatal("gave up while page was still loading")
	}
	e.filling = false
	e.maxY = 2400
	e.tick(16 * time.Millisecond)
	if len(e.applied) != 1 || e.applied[0] != [2]float64{0, 1481} {
		t.Fatalf("applied=%v, want [[0 1481]]", e.applied)
	}
}

// TestScrollRestoreGivesUpOnUserScrollWhileFilling pins that manual scrolling always cancels
// immediately, even while the page is still loading.
func TestScrollRestoreGivesUpOnUserScrollWhileFilling(t *testing.T) {
	e := newFakeScrollEnv()
	e.maxY = 0
	e.filling = true
	e.r.onScrollTo(0, 1481)
	e.tick(16 * time.Millisecond)
	e.r.onUserScroll()
	if e.pendingFrame != nil || e.cancels != 1 {
		t.Fatalf("user scroll while filling did not cancel: pending=%v cancels=%d", e.pendingFrame != nil, e.cancels)
	}
	e.filling = false
	e.maxY = 2400
	e.r.requestCheck()
	if len(e.applied) != 0 {
		t.Fatalf("scrolled after user cancelled: %v", e.applied)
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
	e.tick(placedDuration) // the place is kept for that long
	if e.pendingFrame != nil || len(e.applied) != 1 {
		t.Fatalf("expected frame to stop after replay, applied=%v", e.applied)
	}
	readsAfter := e.reads
	e.r.requestCheck()
	e.r.trackRoute()
	if e.reads != readsAfter {
		t.Fatalf("reads increased after replay: %d -> %d", readsAfter, e.reads)
	}
}

// Back opened Activity at its top and jumped down 2.8 seconds later, because the rows came one by one before the
// place was looked for. What waits for its turn is drawn in the frame in which the place is found.
func TestScrollRestoreDoesNotWaitForWhatComesOneByOne(t *testing.T) {
	e := newFakeScrollEnv()
	e.maxY, e.filling = 3200, true
	e.r.hurry = func() { e.filling = false }
	e.r.onScrollTo(0, 700)
	e.tick(16 * time.Millisecond)
	if len(e.applied) != 1 || e.applied[0] != [2]float64{0, 700} {
		t.Errorf("applied=%v after one frame, want [[0 700]]", e.applied)
	}
}

func TestOnlyWhatIsOnThePageIsDrawnForAReturn(t *testing.T) {
	here, end := context.WithCancel(t.Context())
	gone, leave := context.WithCancel(t.Context())
	defer end()
	drawn := map[string]int{}
	OnReturn(here, func() { drawn["here"]++ })
	OnReturn(gone, func() { drawn["gone"]++ })
	leave()
	left := func() int { returns.mu.Lock(); defer returns.mu.Unlock(); return len(returns.parts) }
	for range 1000 {
		if left() == 1 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	drawForReturn()
	if drawn["here"] != 1 || drawn["gone"] != 0 {
		t.Errorf("drawn %v, want only what is on the page", drawn)
	}
}

// The router moves the focus to the title of the page it goes back to, and the browser scrolls up to it. That took
// the place away again on own pages.
func TestScrollRestoreKeepsThePlaceWhenTheTitleGetsTheFocus(t *testing.T) {
	back := func() *fakeScrollEnv {
		e := newFakeScrollEnv()
		e.maxY, e.filling = 3200, true
		e.r.onScrollTo(0, 700)
		e.filling = false
		e.tick(16 * time.Millisecond)
		return e
	}
	e := back()
	e.r.onScrolled(700)
	e.y = 0
	e.r.onScrolled(0)
	e.tick(16 * time.Millisecond)
	if e.y != 700 {
		t.Errorf("the page stands at %v, want 700", e.y)
	}
	e.tick(placedDuration)
	if e.pendingFrame != nil {
		t.Error("it goes on looking after the page has settled")
	}
	e = back()
	e.y = 300
	e.r.onScrolled(300)
	e.y = 0
	e.r.onScrolled(0)
	for range 5 {
		e.tick(16 * time.Millisecond)
	}
	if e.y != 0 {
		t.Error("somebody who scrolls up is brought back down")
	}
}

// A part of a design.Stage holds no room while it waits, so the page looks finished and is only too short. The
// list in it draws its rows one by one as well, which shows once the part is there.
func TestScrollRestoreDoesNotWaitForAPartWithoutRoom(t *testing.T) {
	e := newFakeScrollEnv()
	e.maxY = 200
	hurries := 0
	e.r.hurry = func() {
		switch hurries++; hurries {
		case 1:
			e.maxY, e.filling = 900, true
		case 2:
			e.maxY, e.filling = 3200, false
		}
	}
	e.r.onScrollTo(0, 700)
	e.tick(16 * time.Millisecond)
	if len(e.applied) != 0 {
		t.Fatalf("applied=%v while the rows are missing", e.applied)
	}
	e.tick(16 * time.Millisecond)
	if len(e.applied) != 1 || e.applied[0] != [2]float64{0, 700} {
		t.Errorf("applied=%v after two frames, want [[0 700]]", e.applied)
	}
}
