// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package update

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/cache"
	"github.com/monstercameron/GoWebFrameWerks/web/pwa"
	"github.com/monstercameron/GoWebFrameWerks/web/realtime"
)

func withStoreHooks(t *testing.T, list func(context.Context) ([]string, error), open func(context.Context, string) (*cache.Cache, error)) {
	t.Helper()
	storeOpsMu.Lock()
	origList, origOpen := listStores, openStore
	if list != nil {
		listStores = list
	}
	if open != nil {
		openStore = open
	}
	storeOpsMu.Unlock()
	t.Cleanup(func() {
		storeOpsMu.Lock()
		listStores, openStore = origList, origOpen
		storeOpsMu.Unlock()
	})
}

func setupOldAppTakeover(t *testing.T, patience time.Duration) (context.Context, *pwa.Controller, *Updates, *atomic.Int32) {
	t.Helper()
	worker := pwa.NewController()
	ctx, owner := rx.NewRootContext(t.Context())
	t.Cleanup(owner.Dispose)
	ctx = realtime.WithBroadcastHub(cache.WithStorage(pwa.WithController(ctx, worker), cache.NewMemoryStorage()), realtime.NewBroadcastHub())
	put := func(store, path, text string) {
		c, err := cache.Open(ctx, store)
		if err == nil {
			err = c.Put(ctx, path, cache.Entry{Status: 200, Body: []byte(text)})
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	put(storePrefix+"1", wholePath, "1")
	put(note, chosenPath, storePrefix+"1")
	put("cashflux-fav1-old", "/index.html", "")
	worker.TriggerUpdateAvailable()

	var loaded atomic.Int32
	u := New(Options{
		Running:  "1",
		Served:   func(context.Context) (string, error) { return "old", nil },
		Now:      func() time.Time { return time.Date(2026, 12, 23, 14, 0, 0, 0, time.UTC) },
		Save:     func(context.Context) error { return nil },
		Reload:   func() { loaded.Add(1) },
		Answer:   20 * time.Millisecond,
		Patience: patience,
	})
	u.Look(ctx)
	return ctx, worker, u, &loaded
}

func TestBackToTheAppBeforeWhenNoteDeletedBetweenExistsAndOpen(t *testing.T) {
	ctx, worker, u, loaded := setupOldAppTakeover(t, 2*time.Second)

	var raced atomic.Bool
	withStoreHooks(t, nil, func(ctx context.Context, name string) (*cache.Cache, error) {
		if name == note && worker.UpdateApplied() && raced.CompareAndSwap(false, true) {
			// Force the exact race: the old worker deletes the note after exists(note)
			// returned true and right before cache.Open(note) creates it again empty.
			_, _ = cache.DeleteCache(ctx, storePrefix+"1")
			_, _ = cache.DeleteCache(ctx, note)
		}
		return cache.Open(ctx, name)
	})

	u.Update(ctx)
	if !raced.Load() {
		t.Fatal("the race between exists and Open did not trigger")
	}
	if now := u.Status(rx.Untracked()); now.Held != "" || now.Busy || loaded.Load() != 1 {
		t.Errorf("got status %+v and loaded %d, want Held:\"\" Busy:false loaded:1", now, loaded.Load())
	}
}

func TestBackToTheAppBeforeCacheErrorDoesNotCountAsTakenOver(t *testing.T) {
	t.Run("CacheNames fails", func(t *testing.T) {
		ctx, worker, u, loaded := setupOldAppTakeover(t, 60*time.Millisecond)
		withStoreHooks(t, func(ctx context.Context) ([]string, error) {
			if worker.UpdateApplied() {
				return nil, errors.New("cache unavailable")
			}
			return cache.CacheNames(ctx)
		}, nil)

		u.Update(ctx)
		if now := u.Status(rx.Untracked()); now.Held != HeldFailed || loaded.Load() != 0 {
			t.Errorf("got status %+v and loaded %d, want Held:%q loaded:0", now, loaded.Load(), HeldFailed)
		}
	})

	t.Run("Open fails", func(t *testing.T) {
		ctx, worker, u, loaded := setupOldAppTakeover(t, 60*time.Millisecond)
		withStoreHooks(t, nil, func(ctx context.Context, name string) (*cache.Cache, error) {
			if name == note && worker.UpdateApplied() {
				return nil, errors.New("cache open failed")
			}
			return cache.Open(ctx, name)
		})

		u.Update(ctx)
		if now := u.Status(rx.Untracked()); now.Held != HeldFailed || loaded.Load() != 0 {
			t.Errorf("got status %+v and loaded %d, want Held:%q loaded:0", now, loaded.Load(), HeldFailed)
		}
	})
}

func TestBackToTheAppBeforeEmptyNoteCountsAsGone(t *testing.T) {
	ctx, worker, u, loaded := setupOldAppTakeover(t, 2*time.Second)

	var emptied atomic.Bool
	withStoreHooks(t, func(ctx context.Context) ([]string, error) {
		if worker.UpdateApplied() && emptied.CompareAndSwap(false, true) {
			_, _ = cache.DeleteCache(ctx, storePrefix+"1")
			_, _ = cache.DeleteCache(ctx, note)
			_, _ = cache.Open(ctx, note) // empty note left behind
		}
		return cache.CacheNames(ctx)
	}, nil)

	u.Update(ctx)
	if now := u.Status(rx.Untracked()); now.Held != "" || now.Busy || loaded.Load() != 1 {
		t.Errorf("got status %+v and loaded %d, want Held:\"\" Busy:false loaded:1", now, loaded.Load())
	}
}
