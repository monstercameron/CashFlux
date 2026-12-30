// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package update_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/cache"
	"github.com/monstercameron/GoWebFrameWerks/web/pwa"
	"github.com/monstercameron/GoWebFrameWerks/web/realtime"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/update"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

const note = "cashflux-web-note"

// browser is what the windows of one browser share. The worker itself is tested in a real one, by
// tools/webpreview/pages/worker.mjs.
type browser struct {
	ctx    context.Context
	worker *pwa.Controller
	served string // by the server, "" without a network
	asked  int
	now    time.Time
}

func newBrowser(t *testing.T, served string) *browser {
	b := &browser{worker: pwa.NewController(), served: served}
	ctx, owner := rx.NewRootContext(t.Context())
	t.Cleanup(owner.Dispose)
	b.ctx = realtime.WithBroadcastHub(cache.WithStorage(pwa.WithController(ctx, b.worker), cache.NewMemoryStorage()), realtime.NewBroadcastHub())
	return b
}

// window is one of its windows, on the version "1".
type window struct {
	*update.Updates
	typing, unsaved, broken atomic.Bool
	saved, loaded           atomic.Int32
}

func (b *browser) open(running string) *window {
	w := &window{}
	w.Updates = update.New(update.Options{
		Running: running,
		Served: func(context.Context) (string, error) {
			b.asked++
			if b.served == "" {
				return "", errors.New("no network")
			}
			return b.served, nil
		},
		Now: func() time.Time { return b.now },
		Save: func(context.Context) error {
			if w.broken.Load() {
				return errors.New("no room")
			}
			w.saved.Add(1)
			w.unsaved.Store(false)
			return nil
		},
		Unsaved: w.unsaved.Load, Typing: w.typing.Load, Reload: func() { w.loaded.Add(1) },
		Answer: 20 * time.Millisecond, Patience: 2 * time.Second,
	})
	return w
}

func (b *browser) put(t *testing.T, store, path, text string) {
	t.Helper()
	c, err := cache.Open(b.ctx, store)
	if err == nil {
		err = c.Put(b.ctx, path, cache.Entry{Status: 200, Body: []byte(text)})
	}
	if err != nil {
		t.Fatal(err)
	}
}

// stores has the worker store a build, and choose it when windows get it.
func (b *browser) stores(t *testing.T, build string, chosen bool) {
	t.Helper()
	b.put(t, "cashflux-web-"+build, "/whole", build)
	if chosen {
		b.put(t, note, "/chosen", "cashflux-web-"+build)
	}
}

func (b *browser) chosen(t *testing.T) string { t.Helper(); return b.noted(t, "/chosen") }

func (b *browser) noted(t *testing.T, path string) string {
	t.Helper()
	c, err := cache.Open(b.ctx, note)
	if err != nil {
		t.Fatal(err)
	}
	entry, _, err := c.Match(b.ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	return string(entry.Body)
}

func (w *window) held(t *testing.T, want update.Held, loaded int32) {
	t.Helper()
	if now := w.Status(rx.Untracked()); now.Held != want || now.Busy {
		t.Errorf("it says %+v, want it held by %q", now, want)
	}
	if got := w.loaded.Load(); got != loaded {
		t.Errorf("the page was loaded %d times, want %d", got, loaded)
	}
}

func TestABuildThatIsNoReleaseAsksForNothing(t *testing.T) {
	b := newBrowser(t, "2")
	w := b.open("")
	w.Look(b.ctx)
	if b.asked != 0 || w.Status(rx.Untracked()).Ready || w.Stored(b.ctx) != update.StoredNever {
		t.Errorf("it asked %d times and says %+v, %q", b.asked, w.Status(rx.Untracked()), w.Stored(b.ctx))
	}
}

func TestItLooksAgainOnlyAfterAWhile(t *testing.T) {
	b := newBrowser(t, "1")
	b.now = time.Date(2026, 12, 23, 14, 0, 0, 0, time.UTC)
	w := b.open("1")
	w.Look(b.ctx)
	b.now = b.now.Add(time.Minute - time.Second)
	w.LookAgain(b.ctx, time.Minute)
	if b.asked != 1 {
		t.Errorf("it asked %d times within a minute, want 1", b.asked)
	}
	b.now = b.now.Add(time.Second)
	w.LookAgain(b.ctx, time.Minute)
	if b.asked != 2 {
		t.Errorf("it asked %d times after a minute, want 2", b.asked)
	}
}

// A connection that says nothing does not keep this window from ever finding a new version.
func TestAServerThatNeverSaysWhatItHas(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		asked := 0
		w := update.New(update.Options{Running: "one", Now: time.Now, Served: func(ctx context.Context) (string, error) {
			asked++
			<-ctx.Done()
			return "", ctx.Err()
		}})
		w.Look(t.Context())
		w.Look(t.Context())
		if asked != 2 {
			t.Errorf("it asked %d times", asked)
		}
	})
}

func TestLookAgainWhenTheClockMovesBack(t *testing.T) {
	t.Run("before any look with zero clock", func(t *testing.T) {
		b := newBrowser(t, "1")
		w := b.open("1")
		w.LookAgain(b.ctx, time.Minute)
		if b.asked != 1 {
			t.Errorf("it asked %d times on first LookAgain, want 1", b.asked)
		}
	})

	t.Run("after clock set back", func(t *testing.T) {
		b := newBrowser(t, "1")
		b.now = time.Date(2026, 12, 23, 14, 0, 0, 0, time.UTC)
		w := b.open("1")
		w.Look(b.ctx)
		if b.asked != 1 {
			t.Fatalf("it asked %d times initially, want 1", b.asked)
		}
		// Clock moves back by an hour; LookAgain must not stay stuck waiting for 14:01.
		b.now = b.now.Add(-time.Hour)
		w.LookAgain(b.ctx, time.Minute)
		if b.asked != 2 {
			t.Errorf("it asked %d times after clock set back, want 2", b.asked)
		}
		// Within a minute of the new time it waits again.
		b.now = b.now.Add(30 * time.Second)
		w.LookAgain(b.ctx, time.Minute)
		if b.asked != 2 {
			t.Errorf("it asked %d times 30s after the check, want 2", b.asked)
		}
		b.now = b.now.Add(30 * time.Second)
		w.LookAgain(b.ctx, time.Minute)
		if b.asked != 3 {
			t.Errorf("it asked %d times 1m after the check, want 3", b.asked)
		}
	})
}

func TestWhenANewVersionIsReady(t *testing.T) {
	for name, c := range map[string]struct {
		served  string
		prepare func(*testing.T, *browser)
		want    bool
	}{
		"the same version":      {"1", func(t *testing.T, b *browser) { b.stores(t, "1", true) }, false},
		"without a network":     {"", func(t *testing.T, b *browser) { b.stores(t, "1", true) }, false},
		"still being stored":    {"2", func(t *testing.T, b *browser) { b.stores(t, "1", true); b.put(t, "cashflux-web-2", "/index.html", "") }, false},
		"stored":                {"2", func(t *testing.T, b *browser) { b.stores(t, "1", true); b.stores(t, "2", false) }, true},
		"another window agreed": {"", func(t *testing.T, b *browser) { b.stores(t, "2", true) }, true},
		"the app before, waiting": {"old", func(t *testing.T, b *browser) {
			b.stores(t, "1", true)
			b.put(t, "cashflux-fav1-old", "/index.html", "")
			b.worker.TriggerUpdateAvailable()
		}, true},
		"stored, while this one's own worker still waits": {"2", func(t *testing.T, b *browser) {
			b.stores(t, "1", true)
			b.put(t, "cashflux-web-2", "/index.html", "")
			b.worker.TriggerUpdateAvailable()
		}, false},
		"chosen, but thrown away":      {"1", func(t *testing.T, b *browser) { b.put(t, note, "/chosen", "cashflux-web-2") }, false},
		"a store of the app before it": {"1", func(t *testing.T, b *browser) { b.put(t, note, "/chosen", "cashflux-old") }, false},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBrowser(t, c.served)
			c.prepare(t, b)
			w := b.open("1")
			w.Look(b.ctx)
			if got := w.Status(rx.Untracked()).Ready; got != c.want {
				t.Errorf("ready is %v, want %v", got, c.want)
			}
		})
	}
}

func TestAVersionThatWentBackIsNotOffered(t *testing.T) {
	for _, why := range []string{"/bad", "/asked"} {
		b := newBrowser(t, "2")
		b.stores(t, "1", true)
		b.stores(t, "2", false)
		b.put(t, note, why, "cashflux-web-2")
		w := b.open("1")
		w.Look(b.ctx)
		if w.Status(rx.Untracked()).Ready {
			t.Errorf("%s: it offers the version again", why)
		}
	}
}

func TestTheVersionBeforeStays(t *testing.T) {
	for name, c := range map[string]struct{ before, want string }{
		"the one so far": {"", "cashflux-web-1"},
		"an older one, when this one never started": {"cashflux-web-0", "cashflux-web-0"},
		"none, when it is the new one":              {"cashflux-web-2", ""},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBrowser(t, "2")
			b.stores(t, "0", false)
			b.stores(t, "1", true)
			b.stores(t, "2", false)
			if c.before != "" {
				b.put(t, note, "/before", c.before)
			}
			w := b.open("1")
			w.Look(b.ctx)
			w.Update(b.ctx)
			w.held(t, "", 1)
			if got := b.noted(t, "/before"); got != c.want {
				t.Errorf("the one before is %q, want %q", got, c.want)
			}
		})
	}
}

func TestUpdate(t *testing.T) {
	b := newBrowser(t, "2")
	b.stores(t, "1", true)
	b.stores(t, "2", false)
	w := b.open("1")
	w.unsaved.Store(true)
	w.Look(b.ctx)
	w.Update(b.ctx)
	w.held(t, "", 1)
	if b.chosen(t) != "cashflux-web-2" || w.saved.Load() != 1 {
		t.Errorf("windows get %q, and it saved %d times", b.chosen(t), w.saved.Load())
	}
}

func TestAWaitingWorkerIsLeftWaiting(t *testing.T) {
	b := newBrowser(t, "2")
	b.stores(t, "1", true)
	b.stores(t, "2", false)
	b.worker.TriggerUpdateAvailable()
	w := b.open("1")
	w.Look(b.ctx)
	w.Update(b.ctx) // the worker that is there hands out the new version
	w.held(t, "", 1)
	if b.worker.UpdateApplied() || b.chosen(t) != "cashflux-web-2" {
		t.Errorf("told: %v, windows get %q", b.worker.UpdateApplied(), b.chosen(t))
	}
}

func TestBackToTheAppBefore(t *testing.T) {
	b := newBrowser(t, "old")
	b.stores(t, "1", true)
	b.put(t, "cashflux-fav1-old", "/index.html", "")
	b.worker.TriggerUpdateAvailable()
	w := b.open("1")
	w.Look(b.ctx)
	go func() { // its worker clears away what it does not know
		for !b.worker.UpdateApplied() {
			time.Sleep(time.Millisecond)
		}
		_, _ = cache.DeleteCache(b.ctx, "cashflux-web-1")
		_, _ = cache.DeleteCache(b.ctx, note)
	}()
	w.Update(b.ctx)
	w.held(t, "", 1)
}

func TestNothingIsLostByAnUpdate(t *testing.T) {
	for name, c := range map[string]struct {
		prepare func(w, other *window)
		want    update.Held
	}{
		"typing here":            {func(w, _ *window) { w.typing.Store(true) }, update.HeldTyping},
		"typing in another":      {func(_, other *window) { other.typing.Store(true) }, update.HeldElsewhere},
		"unsaved in another":     {func(_, other *window) { other.unsaved.Store(true) }, update.HeldElsewhere},
		"this one does not save": {func(w, _ *window) { w.broken.Store(true) }, update.HeldUnsaved},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBrowser(t, "2")
			b.stores(t, "1", true)
			b.stores(t, "2", false)
			w, other := b.open("1"), b.open("1")
			w.Listen(b.ctx)
			other.Listen(b.ctx)
			w.Look(b.ctx)
			c.prepare(w, other)
			w.Update(b.ctx)
			w.held(t, c.want, 0)
			if got := b.chosen(t); got != "cashflux-web-1" {
				t.Errorf("windows get %q", got)
			}
			// Once that is settled, it works.
			for _, each := range []*window{w, other} {
				each.typing.Store(false)
				each.unsaved.Store(false)
				each.broken.Store(false)
			}
			w.Update(b.ctx)
			w.held(t, "", 1)
		})
	}
}

func TestWhetherItStartsWithoutANetwork(t *testing.T) {
	for name, c := range map[string]struct {
		prepare func(*testing.T, *browser)
		want    update.Stored
	}{
		"stored":               {func(t *testing.T, b *browser) { b.stores(t, "1", true) }, update.StoredYes},
		"on its way":           {func(*testing.T, *browser) {}, update.StoredNotYet},
		"a full device":        {func(t *testing.T, b *browser) { b.put(t, note, "/failed", "room") }, update.StoredNoRoom},
		"something else":       {func(t *testing.T, b *browser) { b.put(t, note, "/failed", "other") }, update.StoredFailed},
		"only the newer fails": {func(t *testing.T, b *browser) { b.stores(t, "1", true); b.put(t, note, "/failed", "room") }, update.StoredYes},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBrowser(t, "1")
			c.prepare(t, b)
			if got := b.open("1").Stored(b.ctx); got != c.want {
				t.Errorf("it says %q, want %q", got, c.want)
			}
		})
	}
}

// form is one that somebody has begun to fill in.
func form(ctx context.Context) h.Node {
	design.GuardDirty(ctx, func(*rx.Track) bool { return true })
	return h.Fragment()
}

func TestTheMessage(t *testing.T) {
	b := newBrowser(t, "2")
	b.stores(t, "1", true)
	b.stores(t, "2", false)
	w := b.open("1")
	w.Typing = nil // the forms on the page say it
	frame := update.Frame(w.Updates, func(_ context.Context, _ *router.Context, outlet h.Node) h.Node { return outlet })
	s := webuitest.New(t).Open(t, "/t", "/t", func(ctx context.Context, rc *router.Context) h.Node {
		return frame(realtime.WithBroadcastHub(ctx, realtime.BroadcastHubFromContext(b.ctx)), rc, h.P(h.T("The page"), form(ctx)))
	}, update.Copy)
	if strings.Contains(s.Text(), "new version") {
		t.Fatalf("it says %q before there is one", s.Text())
	}
	w.Look(b.ctx)
	s.WaitFor("the message", func() bool { return strings.Contains(s.Text(), "A new version of CashFlux is ready") })
	s.Press("button", "Open it")
	s.WaitFor("why it waits", func() bool { return strings.Contains(s.Text(), "You have a form open here") })
	s.Press("button", "Later")
	s.WaitFor("the message to go", func() bool { return !strings.Contains(s.Text(), "new version") })
	if w.loaded.Load() != 0 || !strings.Contains(s.Text(), "The page") {
		t.Errorf("the page was loaded %d times and says %q", w.loaded.Load(), s.Text())
	}
}

func TestUpdateFailureScenarios(t *testing.T) {
	t.Run("typing starts during takeover", func(t *testing.T) {
		b := newBrowser(t, "2")
		b.stores(t, "1", true)
		b.stores(t, "2", false)
		w := b.open("1")
		w.Alone = func(_ context.Context, do func()) error {
			do()
			w.typing.Store(true)
			return nil
		}
		w.Look(b.ctx)
		w.Update(b.ctx)
		w.held(t, update.HeldTyping, 0)
	})

	t.Run("save fails after edit during takeover", func(t *testing.T) {
		b := newBrowser(t, "2")
		b.stores(t, "1", true)
		b.stores(t, "2", false)
		w := b.open("1")
		w.Alone = func(_ context.Context, do func()) error {
			do()
			w.unsaved.Store(true)
			w.broken.Store(true)
			return nil
		}
		w.Look(b.ctx)
		w.Update(b.ctx)
		w.held(t, update.HeldUnsaved, 0)
	})

	t.Run("lock interrupted during takeover", func(t *testing.T) {
		b := newBrowser(t, "2")
		b.stores(t, "1", true)
		b.stores(t, "2", false)
		w := b.open("1")
		w.Alone = func(context.Context, func()) error { return errors.New("lock lost") }
		w.Look(b.ctx)
		w.Update(b.ctx)
		w.held(t, update.HeldFailed, 0)
		if got := b.chosen(t); got != "cashflux-web-1" {
			t.Errorf("windows get %q, want cashflux-web-1", got)
		}
	})

	t.Run("context cancelled while waiting for old worker", func(t *testing.T) {
		b := newBrowser(t, "old")
		b.stores(t, "1", true)
		b.put(t, "cashflux-fav1-old", "/index.html", "")
		b.worker.TriggerUpdateAvailable()
		w := b.open("1")
		w.Patience = time.Second
		w.Look(b.ctx)
		ctx, cancel := context.WithCancel(b.ctx)
		go func() {
			for !b.worker.UpdateApplied() {
				time.Sleep(time.Millisecond)
			}
			cancel()
		}()
		w.Update(ctx)
		w.held(t, update.HeldFailed, 0)
	})

	t.Run("stale asked and broken before are cleaned on takeover", func(t *testing.T) {
		b := newBrowser(t, "2")
		b.stores(t, "1", true)
		b.stores(t, "2", false)
		b.put(t, note, "/asked", "cashflux-web-9")
		b.put(t, note, "/before", "cashflux-web-0") // no /whole store for 0
		w := b.open("1")
		w.Look(b.ctx)
		w.Update(b.ctx)
		w.held(t, "", 1)
		if got := b.noted(t, "/asked"); got != "" {
			t.Errorf("/asked = %q, want empty", got)
		}
		if got := b.noted(t, "/before"); got != "cashflux-web-1" {
			t.Errorf("/before = %q, want cashflux-web-1", got)
		}
	})

	t.Run("second window reloads offline after first window agreed", func(t *testing.T) {
		b := newBrowser(t, "2")
		b.stores(t, "1", true)
		b.stores(t, "2", false)
		w1, w2 := b.open("1"), b.open("1")
		w1.Listen(b.ctx)
		w2.Listen(b.ctx)
		w1.Look(b.ctx)
		w1.Update(b.ctx)
		w1.held(t, "", 1)

		// Network goes away; window 2 saves its edits and follows to version 2.
		b.served = ""
		w2.unsaved.Store(true)
		w2.Look(b.ctx)
		if !w2.Status(rx.Untracked()).Ready {
			t.Fatal("window 2 does not see the chosen version")
		}
		w2.Update(b.ctx)
		w2.held(t, "", 1)
		if w2.saved.Load() != 1 {
			t.Errorf("window 2 saved %d times, want 1", w2.saved.Load())
		}
	})

	t.Run("concurrent update calls on one window run once", func(t *testing.T) {
		b := newBrowser(t, "2")
		b.stores(t, "1", true)
		b.stores(t, "2", false)
		w := b.open("1")
		entered, release := make(chan struct{}), make(chan struct{})
		w.Alone = func(_ context.Context, do func()) error {
			close(entered)
			<-release
			do()
			return nil
		}
		w.Look(b.ctx)
		done := make(chan struct{})
		go func() {
			w.Update(b.ctx)
			close(done)
		}()
		<-entered
		w.Update(b.ctx) // ignored while Busy
		close(release)
		<-done
		w.held(t, "", 1)
		if w.saved.Load() != 1 {
			t.Errorf("saved %d times, want 1", w.saved.Load())
		}
	})
}

func TestAWindowThatSavesNothingIsNotOfferedANewVersion(t *testing.T) {
	b := newBrowser(t, "2")
	b.stores(t, "1", true)
	b.stores(t, "2", false)
	var loaded atomic.Int32
	w := update.New(update.Options{
		Running: "1",
		Served:  func(context.Context) (string, error) { return "2", nil },
		Now:     func() time.Time { return b.now },
		Reload:  func() { loaded.Add(1) },
	})
	w.Look(b.ctx)
	if w.Status(rx.Untracked()).Ready {
		t.Error("a window with no Save offered to open a new version")
	}
	w.Update(b.ctx)
	if got := w.Status(rx.Untracked()); got.Held != update.HeldUnsaved || loaded.Load() != 0 {
		t.Errorf("got status %+v, loaded %d; want HeldUnsaved and 0", got, loaded.Load())
	}
}

func TestStoredNowUpdates(t *testing.T) {
	b := newBrowser(t, "1")
	w := b.open("1")
	if got := w.StoredNow(rx.Untracked()); got != update.StoredNotYet {
		t.Fatalf("initial StoredNow = %q, want %q", got, update.StoredNotYet)
	}
	b.put(t, note, "/failed", "room")
	w.RefreshStored(b.ctx)
	if got := w.StoredNow(rx.Untracked()); got != update.StoredNoRoom {
		t.Fatalf("StoredNow after quota error = %q, want %q", got, update.StoredNoRoom)
	}
	b.stores(t, "1", true)
	w.Look(b.ctx)
	if got := w.StoredNow(rx.Untracked()); got != update.StoredYes {
		t.Fatalf("StoredNow after store complete = %q, want %q", got, update.StoredYes)
	}
}
