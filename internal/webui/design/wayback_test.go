// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// TestWayBackAfterStayKeepsReadingDrawer pins R11: when a form has unsaved changes and the user
// answers "Stay" before later answering "Leave", WayBack must not issue a history.back() while
// dirty (which in wasm causes router.revertTo to overwrite the reading drawer history slot).
func TestWayBackAfterStayKeepsReadingDrawer(t *testing.T) {
	answers := []bool{false, true} // first Stay, then Leave
	asked := 0
	backCallsWhileDirty := 0
	backCallsClean := 0
	var rt *Runtime
	prevStepBack := stepBack
	stepBack = func(rc *router.Context) {
		if rt != nil && rt.Unsaved() {
			backCallsWhileDirty++
		} else {
			backCallsClean++
		}
		rc.Back()
	}
	t.Cleanup(func() { stepBack = prevStepBack })
	prevGuard := guardDirty
	guardDirty = func(ctx context.Context, isDirty rx.Getter[bool], opts ...router.DirtyLeaveOptions) func() {
		opt := opts[0]
		opt.Confirm = func(string) bool {
			ans := false
			if asked < len(answers) {
				ans = answers[asked]
			}
			asked++
			return ans
		}
		return router.GuardDirty(ctx, isDirty, opt)
	}
	t.Cleanup(func() { guardDirty = prevGuard })

	ctx, owner := rx.NewRootContext(t.Context())
	defer owner.Dispose()
	rt = &Runtime{Commits: rx.New(uint64(0))}
	ctx = Provide(ctx, rt)
	mux := router.New()
	mux.Handle("/budgets", func(context.Context, *router.Context) h.Node { return h.Div() })
	rc := mux.Bind(ctx, "/budgets", nil)
	ctx = router.WithContext(ctx, rc)
	kind := func(q url.Values) DrawerKind {
		switch {
		case q.Get("edit") != "":
			return FormDrawer
		case q.Get("open") != "":
			return ReadingDrawer
		default:
			return NoDrawer
		}
	}
	wb := NewWayBack(ctx, rc, kind)
	rc.Navigate("/budgets?open=food", router.WithScroll(false))
	rc.Navigate("/budgets?edit=food", router.WithScroll(false))
	rx.Flush(ctx)

	formCtx, formOwner := rx.NewRootContext(ctx)
	dirty := rx.New(true)
	GuardDirty(formCtx, dirty.Get)

	// First attempt: user answers Stay. Must stay on edit and never call history Back while dirty.
	if !wb.Go() {
		t.Fatal("first Go() returned false")
	}
	if backCallsWhileDirty != 0 {
		t.Fatalf("WayBack called Back %d time(s) while dirty on Stay", backCallsWhileDirty)
	}
	if got := rc.PeekQuery("edit"); got != "food" {
		t.Fatalf("after Stay, edit=%q, want food", got)
	}
	if len(wb.been) != 3 || wb.been[1] != "/budgets?open=food" {
		t.Fatalf("after Stay, been=%v, want reading drawer intact at index 1", wb.been)
	}

	// Second attempt: user answers Leave. Must land on the opened budget, not the list.
	if !wb.Go() {
		t.Fatal("second Go() returned false")
	}
	if backCallsWhileDirty != 0 {
		t.Fatalf("WayBack called Back %d time(s) while dirty on Leave", backCallsWhileDirty)
	}
	if got := rc.PeekQuery("open"); got != "food" || rc.PeekQuery("edit") != "" {
		t.Fatalf("after Leave, open=%q edit=%q, want open=food", got, rc.PeekQuery("edit"))
	}
	// Simulate unmounting the form drawer after leaving it.
	dirty.Set(false)
	formOwner.Dispose()
	rx.Flush(ctx)
	// Allow scheduleDropDup to drop the duplicate history entry without flaking on busy runners.
	for range 40 {
		time.Sleep(5 * time.Millisecond)
		rx.Flush(ctx)
		if backCallsClean == 1 {
			break
		}
	}
	if backCallsClean != 1 {
		t.Fatalf("expected 1 clean Back() to drop duplicate entry, got %d", backCallsClean)
	}
	if got := rc.PeekQuery("open"); got != "food" {
		t.Fatalf("after duplicate history drop, open=%q, want food", got)
	}
	// Browser Back from the reading drawer must return straight to the list.
	rc.Back()
	rx.Flush(ctx)
	if got := rc.PeekQuery("open"); got != "" {
		t.Errorf("after Back from reading drawer, open=%q, want empty (list)", got)
	}
	if asked != 2 {
		t.Errorf("asked %d times, want 2 (Stay then Leave)", asked)
	}
}

// TestWayBackDelayedUnmountDropsDuplicateEntry pins F9: when the form drawer stays mounted past
// tick 0 while the reading drawer reloads asynchronously (as in real wasm), WayBack must still
// drop the duplicate reading-drawer history slot once the form becomes clean and unmounts.
func TestWayBackDelayedUnmountDropsDuplicateEntry(t *testing.T) {
	backCallsWhileDirty := 0
	backCallsClean := 0
	var rt *Runtime
	prevStepBack := stepBack
	stepBack = func(rc *router.Context) {
		if rt != nil && rt.Unsaved() {
			backCallsWhileDirty++
		} else {
			backCallsClean++
		}
		rc.Back()
	}
	t.Cleanup(func() { stepBack = prevStepBack })
	prevGuard := guardDirty
	guardDirty = func(ctx context.Context, isDirty rx.Getter[bool], opts ...router.DirtyLeaveOptions) func() {
		opt := opts[0]
		opt.Confirm = func(string) bool { return true }
		return router.GuardDirty(ctx, isDirty, opt)
	}
	t.Cleanup(func() { guardDirty = prevGuard })

	ctx, owner := rx.NewRootContext(t.Context())
	defer owner.Dispose()
	rt = &Runtime{Commits: rx.New(uint64(0))}
	ctx = Provide(ctx, rt)
	mux := router.New()
	mux.Handle("/budgets", func(context.Context, *router.Context) h.Node { return h.Div() })
	rc := mux.Bind(ctx, "/budgets", nil)
	ctx = router.WithContext(ctx, rc)
	kind := func(q url.Values) DrawerKind {
		switch {
		case q.Get("edit") != "":
			return FormDrawer
		case q.Get("open") != "":
			return ReadingDrawer
		default:
			return NoDrawer
		}
	}
	wb := NewWayBack(ctx, rc, kind)
	rc.Navigate("/budgets?open=food", router.WithScroll(false))
	rc.Navigate("/budgets?edit=food", router.WithScroll(false))
	rx.Flush(ctx)

	formCtx, formOwner := rx.NewRootContext(ctx)
	dirty := rx.New(true)
	GuardDirty(formCtx, dirty.Get)

	if !wb.Go() {
		t.Fatal("Go() returned false")
	}
	if backCallsWhileDirty != 0 {
		t.Fatalf("WayBack called Back %d time(s) while dirty", backCallsWhileDirty)
	}
	// Tick 0 fires while the form is still mounted and dirty (async drawer reload in wasm).
	time.Sleep(15 * time.Millisecond)
	rx.Flush(ctx)
	if backCallsWhileDirty != 0 {
		t.Fatalf("WayBack called Back %d time(s) before unmount", backCallsWhileDirty)
	}
	// Now the async reload completes and unmounts the form drawer.
	dirty.Set(false)
	formOwner.Dispose()
	rx.Flush(ctx)
	time.Sleep(50 * time.Millisecond)
	rx.Flush(ctx)
	if backCallsClean != 1 {
		t.Fatalf("expected 1 clean Back() to drop duplicate entry after delayed unmount, got %d", backCallsClean)
	}
	rc.Back()
	rx.Flush(ctx)
	if got := rc.PeekQuery("open"); got != "" {
		t.Errorf("after one Back from reading drawer, open=%q, want empty (list)", got)
	}
}

// TestWayBackCollapsedSlotKeepsReadingDrawer pins F7: when a direct browser Back -> Stay caused
// router.revertTo to overwrite the reading-drawer history slot with the form URL, a later
// Cancel -> Leave must land on and stay on the reading drawer instead of stepping Back to the list.
func TestWayBackCollapsedSlotKeepsReadingDrawer(t *testing.T) {
	backCallsClean := 0
	var rt *Runtime
	prevStepBack := stepBack
	stepBack = func(rc *router.Context) {
		if rt == nil || !rt.Unsaved() {
			backCallsClean++
		}
		rc.Back()
	}
	t.Cleanup(func() { stepBack = prevStepBack })
	prevGuard := guardDirty
	guardDirty = func(ctx context.Context, isDirty rx.Getter[bool], opts ...router.DirtyLeaveOptions) func() {
		opt := opts[0]
		opt.Confirm = func(string) bool { return true }
		return router.GuardDirty(ctx, isDirty, opt)
	}
	t.Cleanup(func() { guardDirty = prevGuard })

	ctx, owner := rx.NewRootContext(t.Context())
	defer owner.Dispose()
	rt = &Runtime{Commits: rx.New(uint64(0))}
	ctx = Provide(ctx, rt)
	mux := router.New()
	mux.Handle("/budgets", func(context.Context, *router.Context) h.Node { return h.Div() })
	rc := mux.Bind(ctx, "/budgets", nil)
	ctx = router.WithContext(ctx, rc)
	kind := func(q url.Values) DrawerKind {
		switch {
		case q.Get("edit") != "":
			return FormDrawer
		case q.Get("open") != "":
			return ReadingDrawer
		default:
			return NoDrawer
		}
	}
	wb := NewWayBack(ctx, rc, kind)
	// Simulate the collapsed browser history left by direct Back -> Stay (router.revertTo):
	// router history is ["/budgets", "/budgets?edit=food"], while wb.been still lists open=food.
	rc.Navigate("/budgets?edit=food", router.WithScroll(false))
	rx.Flush(ctx)
	wb.been = []string{"/budgets", "/budgets?open=food", "/budgets?edit=food"}

	formCtx, formOwner := rx.NewRootContext(ctx)
	dirty := rx.New(true)
	GuardDirty(formCtx, dirty.Get)

	if !wb.Go() {
		t.Fatal("Go() returned false")
	}
	dirty.Set(false)
	formOwner.Dispose()
	rx.Flush(ctx)
	for range 40 {
		time.Sleep(5 * time.Millisecond)
		rx.Flush(ctx)
		if backCallsClean == 1 {
			break
		}
	}
	if backCallsClean != 1 {
		t.Fatalf("expected 1 clean Back() attempt, got %d", backCallsClean)
	}
	rx.Flush(ctx)
	if got := rc.PeekQuery("open"); got != "food" {
		t.Fatalf("after Leave on collapsed slot, open=%q (loc=%s), want food", got, rc.Location(rx.Untracked()))
	}
	// One subsequent browser Back from the reading drawer must return straight to /budgets.
	rc.Back()
	rx.Flush(ctx)
	if got := rc.PeekQuery("open"); got != "" {
		t.Errorf("after one Back from reading drawer, open=%q, want empty (list)", got)
	}
}
