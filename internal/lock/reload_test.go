// SPDX-License-Identifier: MIT

package lock_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/lock"
)

type reloadWindow struct {
	*window
	reloads atomic.Int32
	unsaved []bool
	mu      sync.Mutex
}

func startReloadable(t *testing.T, s *storage, notify func()) *reloadWindow {
	t.Helper()
	rw := &reloadWindow{window: &window{T: t, box: &box{storage: s, open: s.passcode == "", at: s.changed}, now: time.Date(2026, 5, 4, 8, 0, 0, 0, time.UTC)}}
	app, err := appstate.New(ioDiscard{}, false)
	ok(t, err)
	t.Cleanup(func() { _ = app.Store().Close() })
	rw.app = app
	rw.place = keep.NewPlace(rw.box, func(raw string) (string, error) { return rw.Undo(raw) })
	rw.keeper = keep.New(rw.place, keep.Options{After: func(time.Duration, func()) func() { return func() {} }})
	rw.Lock = lock.New(lock.Options{
		Place: rw.place, Keeper: rw.keeper, Vault: rw.box, Cipher: plainly{}, Tries: rw.box,
		Account: func(id string) (string, bool) { return id, true },
		Observers: []kernel.Observer{observer(func(r kernel.Receipt) {
			rw.done = append(rw.done, r.Command)
		})},
		Tell: func(locked bool) {
			rw.mu.Lock()
			rw.told = append(rw.told, locked)
			rw.mu.Unlock()
		},
		TellUnsaved: func(u bool) {
			rw.mu.Lock()
			rw.unsaved = append(rw.unsaved, u)
			rw.mu.Unlock()
		},
		Reload:       func() { rw.reloads.Add(1) },
		NotifyLocked: notify,
		Now:          func() time.Time { return rw.now },
		Salt:         func() (string, error) { return "salt", nil },
	})
	rw.place.WithKey(rw.Lock)
	_, _ = rw.keeper.Open(t.Context(), device.New(app, device.Options{Drawer: rw.place, Observers: []kernel.Observer{rw.keeper}}))
	return rw
}

type ioDiscard struct{}

func (ioDiscard) Write(p []byte) (int, error) { return len(p), nil }

// A save that works reloads the page so CashFlux starts at the lock screen with nothing opened.
func TestLockReloadsAfterSave(t *testing.T) {
	s := one(t)
	w := startReloadable(t, s, nil)
	ok(t, w.set("", first))
	w.add("two")

	ok(t, w.LockNow(t.Context()))
	if !w.Locked() || w.Unsaved() {
		t.Fatalf("locked=%v unsaved=%v, want true/false", w.Locked(), w.Unsaved())
	}
	if got := w.reloads.Load(); got != 1 {
		t.Fatalf("reloads = %d, want 1", got)
	}

	// Simulate the reloaded page: starts locked with nothing opened, and unlock brings back both events.
	fresh := startReloadable(t, s, nil)
	if !fresh.Locked() {
		t.Fatal("reloaded page did not start locked")
	}
	fresh.shows()
	ok(t, fresh.Unlock(t.Context(), first))
	fresh.shows("one", "two")
	if fresh.reloads.Load() != 0 {
		t.Fatalf("reloaded page triggered %d reloads", fresh.reloads.Load())
	}
}

// When saving fails, the page is still covered behind the lock screen, nothing is reloaded, the
// household stays in memory, and the lock screen reports that something is not saved yet.
func TestLockKeepsUnsavedWhenSaveFails(t *testing.T) {
	s := one(t)
	w := startReloadable(t, s, nil)
	ok(t, w.set("", first))
	w.add("unsaved")

	s.fails = keep.ErrFull
	ok(t, w.LockNow(t.Context()))
	if !w.Locked() {
		t.Fatal("page was not covered behind the lock screen")
	}
	if got := w.reloads.Load(); got != 0 {
		t.Fatalf("reloads = %d, want 0 when save failed", got)
	}
	if !w.Unsaved() {
		t.Fatal("Unsaved() = false, want true")
	}
	w.shows("one", "unsaved")

	// Once storage works again and the person unlocks, the unsaved change is saved and the notice clears.
	s.fails = nil
	ok(t, w.Unlock(t.Context(), first))
	if w.Locked() || w.Unsaved() {
		t.Fatalf("after unlock: locked=%v unsaved=%v, want false/false", w.Locked(), w.Unsaved())
	}
	w.shows("one", "unsaved")

	check := start(t, s)
	ok(t, check.Unlock(t.Context(), first))
	check.shows("one", "unsaved")
}

// A second open window locks as well: reloading when clean, and keeping its unsaved changes when saving fails.
func TestSecondWindowLocksAndKeepsUnsaved(t *testing.T) {
	t.Run("clean second window reloads too", func(t *testing.T) {
		s := one(t)
		var second *reloadWindow
		w1 := startReloadable(t, s, func() {
			if second != nil {
				_ = second.LockElsewhere(t.Context())
			}
		})
		ok(t, w1.set("", first))
		second = startReloadable(t, s, nil)
		ok(t, second.Unlock(t.Context(), first))
		second.shows("one")

		w1.add("from-one")
		ok(t, w1.LockNow(t.Context()))
		if w1.reloads.Load() != 1 {
			t.Fatalf("w1 reloads = %d, want 1", w1.reloads.Load())
		}
		if !second.Locked() || second.Unsaved() || second.reloads.Load() != 1 {
			t.Fatalf("w2 locked=%v unsaved=%v reloads=%d, want true/false/1", second.Locked(), second.Unsaved(), second.reloads.Load())
		}
	})

	t.Run("dirty second window locks without losing unsaved changes", func(t *testing.T) {
		s := one(t)
		var second *reloadWindow
		w1 := startReloadable(t, s, func() {
			if second != nil {
				_ = second.LockElsewhere(t.Context())
			}
		})
		ok(t, w1.set("", first))
		second = startReloadable(t, s, nil)
		ok(t, second.Unlock(t.Context(), first))
		second.shows("one")

		// Both windows edit concurrently: w1 saves and locks first, so w2's save hits ErrChanged.
		w1.add("from-one")
		second.add("from-two")
		ok(t, w1.LockNow(t.Context()))
		if w1.reloads.Load() != 1 {
			t.Fatalf("w1 reloads = %d, want 1", w1.reloads.Load())
		}
		if !second.Locked() {
			t.Fatal("w2 did not lock")
		}
		if second.reloads.Load() != 0 {
			t.Fatalf("w2 reloaded with unsaved changes: %d", second.reloads.Load())
		}
		if !second.Unsaved() {
			t.Fatal("w2 did not report unsaved changes on its lock screen")
		}
		second.shows("from-two", "one")
	})
}

// Calling LockNow twice, concurrently, or on a page that already started locked never causes a reload loop.
func TestLockDoesNotReloadTwice(t *testing.T) {
	s := one(t)
	w := startReloadable(t, s, nil)
	ok(t, w.set("", first))

	var wg sync.WaitGroup
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = w.LockNow(context.Background())
		}()
	}
	wg.Wait()
	ok(t, w.LockNow(t.Context()))
	ok(t, w.LockElsewhere(t.Context()))
	if got := w.reloads.Load(); got != 1 {
		t.Fatalf("reloads = %d, want 1", got)
	}

	// Fresh page started locked after reload: locking or Look must never reload.
	fresh := startReloadable(t, s, nil)
	ok(t, fresh.LockNow(t.Context()))
	ok(t, fresh.LockElsewhere(t.Context()))
	ok(t, fresh.Look(t.Context()))
	if got := fresh.reloads.Load(); got != 0 {
		t.Fatalf("reloads on already-locked page = %d, want 0", got)
	}
}

// When another window changes the passcode, a clean window reloads and a dirty window stays locked with
// its unsaved changes kept in memory.
func TestReopenOnPasscodeChangeReloadsWhenCleanAndKeepsUnsaved(t *testing.T) {
	t.Run("clean", func(t *testing.T) {
		s := one(t)
		w1 := startReloadable(t, s, nil)
		w2 := startReloadable(t, s, nil)
		ok(t, w1.set("", first))
		ok(t, w2.Look(t.Context()))
		if !w2.Locked() || w2.Unsaved() || w2.reloads.Load() != 1 {
			t.Fatalf("w2 locked=%v unsaved=%v reloads=%d", w2.Locked(), w2.Unsaved(), w2.reloads.Load())
		}
	})
	t.Run("unsaved", func(t *testing.T) {
		s := one(t)
		w1 := startReloadable(t, s, nil)
		w2 := startReloadable(t, s, nil)
		w2.add("draft")
		ok(t, w1.set("", first))
		ok(t, w2.Look(t.Context()))
		if !w2.Locked() || !w2.Unsaved() || w2.reloads.Load() != 0 {
			t.Fatalf("w2 locked=%v unsaved=%v reloads=%d", w2.Locked(), w2.Unsaved(), w2.reloads.Load())
		}
		w2.shows("draft", "one")
	})
}
