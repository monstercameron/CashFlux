// SPDX-License-Identifier: MIT

//go:build js && wasm

// Package browserstore is the app's single persistence primitive: an IndexedDB-
// backed key-value store that replaces localStorage entirely, so CashFlux depends
// on no localStorage at all. It keeps an in-memory cache (loaded from IndexedDB
// once at boot, migrating any legacy localStorage entries in) so callers get a
// synchronous Get/Set/Remove API — the same shape localStorage had — while writes
// persist to IndexedDB asynchronously.
//
// Being a low-level package (no app/uistate imports), it is importable everywhere —
// the SQLite-dataset persistence, the workspace registry, bootstrap flags, i18n,
// and API keys all route through it, with no import cycles.
package browserstore

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/idbwait"
)

const (
	// idbName is intentionally distinct from the artifact store's "cashflux" database
	// (internal/artifactstore) — sharing a name + version means whichever opens first
	// creates its object store and the other's onupgradeneeded never fires, so its
	// store is missing and transactions throw. A separate database avoids that.
	idbStoreName = "kv"
	keyPrefix    = "cashflux:"
)

var (
	idbName   = "cashflux-kv"
	mu        sync.Mutex
	cache     = map[string]string{}
	pending   = map[string]int{}
	db        js.Value
	dbClosed  bool
	dbOnClose js.Func
	ready     bool
	durable   bool
)

var openWaitLimit = 30 * time.Second

// Init opens IndexedDB, loads all entries into the in-memory cache, and migrates
// any legacy localStorage "cashflux:" keys in on first run. It BLOCKS until the
// load completes — safe because callers invoke it from the boot goroutine after the
// wasm runtime is initialized (never at package-init). Falls back to a localStorage
// mirror if IndexedDB is unavailable, so the app still runs. Idempotent.
func Init() {
	if ready {
		return
	}
	slog.Info("protected storage boot stage", "stage", "open", "status", "started")
	defer func() {
		ready = true
		if durable && secureInitErr == nil {
			if err := initializeSecureBounded(); err != nil {
				secureInitErr = err
				slog.Error("protected storage requires recovery", "error", err)
			}
		}
		slog.Info("protected storage boot stage", "stage", "open", "status", "complete", "error", secureInitErr)
	}()
	// Start listening before the load, so a write another tab makes while this
	// one is still opening IndexedDB is not missed.
	StartCrossTab()
	ctx, cancel := context.WithTimeout(context.Background(), openWaitLimit)
	defer cancel()
	opened, openErr := idbwait.Open(ctx, idbName, 1, idbStoreName)
	switch {
	case errors.Is(openErr, idbwait.ErrUnavailable), errors.Is(openErr, idbwait.ErrOpenFailed):
		durable = false
		mirrorLocalStorage()
		return
	case errors.Is(openErr, idbwait.ErrOpenThrown):
		mu.Lock()
		secureInitErr = openErr
		mu.Unlock()
		durable = false
		mirrorLocalStorage()
		slog.Error("protected storage refused by browser", "error", openErr)
		return
	case openErr != nil:
		mu.Lock()
		secureInitErr = fmt.Errorf("IndexedDB open/load did not finish within %s: %w", openWaitLimit, openErr)
		mu.Unlock()
		durable = false
		slog.Error("protected storage boot paused; saved records were kept", "error", secureInitErr)
		return
	}
	// Guard: if the expected object store is absent (or inspecting it throws), fall back
	// to the localStorage mirror rather than transacting against a broken DB.
	hasStore := false
	func() {
		defer func() { _ = recover() }()
		hasStore = opened.Truthy() && opened.Get("objectStoreNames").Call("contains", idbStoreName).Bool()
	}()
	if !hasStore {
		func() { defer func() { _ = recover() }(); opened.Call("close") }()
		db = js.Value{}
		durable = false
		mirrorLocalStorage()
		return
	}
	mu.Lock()
	attachDBLocked(opened)
	durable = true
	mu.Unlock()
}

// attachDBLocked installs opened as the active IndexedDB handle and tracks browser-initiated
// unexpected closes (such as clearing site data while the tab stays open). Caller holds mu.
func attachDBLocked(opened js.Value) {
	if dbOnClose.Truthy() {
		dbOnClose.Release()
		dbOnClose = js.Func{}
	}
	db = opened
	dbClosed = false
	if !opened.Truthy() {
		return
	}
	onClose := js.FuncOf(func(js.Value, []js.Value) any {
		mu.Lock()
		if db.Equal(opened) {
			dbClosed = true
		}
		mu.Unlock()
		return nil
	})
	dbOnClose = onClose
	func() {
		defer func() { _ = recover() }()
		opened.Set("onclose", onClose)
	}()
}

// reopenDB opens a fresh IndexedDB handle after the browser unexpectedly closed the previous one
// (for example when the person cleared site data while CashFlux stayed open).
func reopenDB(ctx context.Context) (js.Value, error) {
	mu.Lock()
	canReopen := durable && secureInitErr == nil
	old := db
	mu.Unlock()
	if !canReopen {
		if secureInitErr != nil {
			return js.Value{}, secureInitErr
		}
		return js.Value{}, errors.New("IndexedDB is unavailable; write was not persisted")
	}
	openCtx, cancel := context.WithTimeout(ctx, openWaitLimit)
	defer cancel()
	opened, openErr := idbwait.Open(openCtx, idbName, 1, idbStoreName)
	if openErr != nil {
		return js.Value{}, openErr
	}
	hasStore := false
	func() {
		defer func() { _ = recover() }()
		hasStore = opened.Truthy() && opened.Get("objectStoreNames").Call("contains", idbStoreName).Bool()
	}()
	if !hasStore {
		func() { defer func() { _ = recover() }(); opened.Call("close") }()
		return js.Value{}, errors.New("IndexedDB object store is unavailable after reopen")
	}
	mu.Lock()
	// Avoid clobbering a concurrent reopen that already replaced old.
	if db.Equal(old) || dbClosed || !db.Truthy() {
		attachDBLocked(opened)
	} else {
		func() { defer func() { _ = recover() }(); opened.Call("close") }()
	}
	cur := db
	mu.Unlock()
	return cur, nil
}

// Durable reports whether IndexedDB is available as the persistence backend.
// It is false after Init falls back to the in-memory/localStorage mirror, where
// writes cannot be acknowledged as durable.
func Durable() bool { return durable }

// mirrorLocalStorage copies localStorage cashflux:* entries into the cache without
// touching localStorage — the no-IndexedDB fallback path.
func mirrorLocalStorage() {
	if idbName != "cashflux-kv" {
		return
	}
	defer func() { _ = recover() }()
	ls := js.Global().Get("localStorage")
	if !ls.Truthy() {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	for i := 0; i < ls.Get("length").Int(); i++ {
		k := ls.Call("key", i)
		if k.Truthy() && strings.HasPrefix(k.String(), keyPrefix) {
			if v := ls.Call("getItem", k.String()); v.Truthy() {
				cache[k.String()] = v.String()
			}
		}
	}
}

// Get returns the value for key and whether present.
// A protected-storage failure panics with *RecordError instead of pretending
// data is absent. Error-aware callers should use GetSecure from a goroutine.
func Get(key string) (string, bool) {
	mu.Lock()
	defer mu.Unlock()
	if err := cachedError(key); err != nil {
		panic(&RecordError{Key: key, Err: err})
	}
	v, ok := cache[key]
	return v, ok
}

// GetString returns the value for key, or "" when absent (localStorage-style).
func GetString(key string) string { v, _ := Get(key); return v }

// Set is the compatibility entry point to encrypted persistence. Its cache is
// tentative, allowing existing synchronous read/modify/write callers to compose
// pending changes. Returning does not acknowledge a save. Use SetSecure for a
// durable result, and GetSecure to read the committed value. Transient keys stay
// in memory. There is no raw persistent Set API.
func Set(key, val string) {
	if atrest.Classify(key) == atrest.ShouldNotPersist || !db.Truthy() {
		SetMemory(key, val)
		return
	}
	mu.Lock()
	if err := readErrors[key]; err != nil {
		mu.Unlock()
		logWriteError(key)(&RecordError{Key: key, Err: err})
		return
	}
	cache[key] = val
	pending[key]++
	mu.Unlock()
	SetSecure(key, val, func(err error) {
		mu.Lock()
		pending[key]--
		if pending[key] == 0 {
			delete(pending, key)
		}
		mu.Unlock()
		logWriteError(key)(err)
	})
}

// SetThen encrypts and commits key→val, then invokes done() only on success.
// Failures leave the committed cache unchanged and are logged. Use SetSecure
// when the caller also needs an error callback.
// It does NOT block, which matters because calls from JS-invoked handlers would
// deadlock the event loop if they waited for the IndexedDB callback.
func SetThen(key, val string, done func()) {
	SetDurable(key, val, func(err error) {
		if err != nil {
			slog.Error("browserstore write failed", "key", key, "error", err)
			return
		}
		if done != nil {
			done()
		}
	})
}

// SetDurable writes key→val in a strict-durability IndexedDB transaction. The
// in-memory cache is updated only after the transaction's complete event. If
// IndexedDB is unavailable, or the transaction errors or aborts, the cache is
// left unchanged and done receives an error. The callback is asynchronous when
// IndexedDB is available and never blocks the browser event loop.
func SetDurable(key, val string, done func(error)) {
	SetSecure(key, val, done)
}

// RemoveDurable removes key in a strict-durability IndexedDB transaction. The
// in-memory cache is updated only after the transaction's complete event. If
// IndexedDB is unavailable, or the transaction errors or aborts, the cache is
// left unchanged and done receives an error.
func RemoveDurable(key string, done func(error)) {
	RemoveSecure(key, done)
}

func jsPanicError(context string, recovered any) error {
	return fmt.Errorf("%s: %s", context, idbwait.PanicReason(recovered))
}

// Remove deletes a key from the cache and IndexedDB.
func Remove(key string) {
	if !db.Truthy() || atrest.Classify(key) == atrest.ShouldNotPersist {
		mu.Lock()
		delete(cache, key)
		mu.Unlock()
		return
	}
	mu.Lock()
	delete(cache, key)
	pending[key]++
	mu.Unlock()
	RemoveSecure(key, func(err error) {
		mu.Lock()
		pending[key]--
		if pending[key] == 0 {
			delete(pending, key)
		}
		mu.Unlock()
		logWriteError(key)(err)
	})
}

// RegisterJSBridge exposes the store to vendored JS (the music player, the
// widget-builder canvas shim) as window.cashfluxStore{Get,Set,Remove}, so even JS
// persistence routes through IndexedDB and the app touches no localStorage at all.
// Get is synchronous (in-memory cache); Set/Remove persist asynchronously.
func RegisterJSBridge() {
	js.Global().Set("cashfluxStoreGet", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) < 1 {
			return nil
		}
		if v, ok := Get(args[0].String()); ok {
			return v
		}
		return nil
	}))
	js.Global().Set("cashfluxStoreSet", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) >= 2 {
			Set(args[0].String(), args[1].String())
		}
		return nil
	}))
	js.Global().Set("cashfluxStoreRemove", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) >= 1 {
			Remove(args[0].String())
		}
		return nil
	}))
}

// Keys returns all cached keys (used by the wipe to enumerate).
func Keys() []string {
	mu.Lock()
	defer mu.Unlock()
	out := make([]string, 0, len(cache)+len(deferredKeys))
	for k := range deferredKeys {
		if !db.Truthy() {
			break
		}
		if _, cached := cache[k]; !cached {
			out = append(out, k)
		}
	}
	for k := range cache {
		out = append(out, k)
	}
	return out
}
