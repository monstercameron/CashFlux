// SPDX-License-Identifier: MIT

//go:build js && wasm

package browserdisk_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/keep/browserdisk"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/keyring"
	"github.com/monstercameron/CashFlux/internal/saved"
)

type eraseEnv struct {
	ls            map[string]string
	fireStorage   func(key, value string)
	broadcasts    []string
	fireBroadcast func(msg string)
	waited        int
}

func installEraseEnv(t *testing.T) *eraseEnv {
	t.Helper()
	env := &eraseEnv{ls: map[string]string{}}
	listeners := map[string][]js.Value{}
	var bcListeners []js.Value

	global := js.Global()
	obj := global.Get("Object")
	origLS := obj.Call("getOwnPropertyDescriptor", global, "localStorage")
	origDoc := obj.Call("getOwnPropertyDescriptor", global, "document")
	origAdd := obj.Call("getOwnPropertyDescriptor", global, "addEventListener")
	origBC := obj.Call("getOwnPropertyDescriptor", global, "BroadcastChannel")

	ls := global.Get("Object").New()
	obj.Call("defineProperty", ls, "length", map[string]any{
		"configurable": true,
		"get": js.FuncOf(func(_ js.Value, _ []js.Value) any {
			return len(env.ls)
		}),
	})
	ls.Set("key", js.FuncOf(func(_ js.Value, args []js.Value) any {
		idx := args[0].Int()
		i := 0
		for k := range env.ls {
			if i == idx {
				return k
			}
			i++
		}
		return js.Null()
	}))
	ls.Set("getItem", js.FuncOf(func(_ js.Value, args []js.Value) any {
		v, ok := env.ls[args[0].String()]
		if !ok {
			return js.Null()
		}
		return v
	}))
	ls.Set("setItem", js.FuncOf(func(_ js.Value, args []js.Value) any {
		env.ls[args[0].String()] = args[1].String()
		return nil
	}))
	ls.Set("removeItem", js.FuncOf(func(_ js.Value, args []js.Value) any {
		delete(env.ls, args[0].String())
		return nil
	}))

	doc := global.Get("Object").New()
	doc.Set("visibilityState", "visible")
	doc.Set("addEventListener", js.FuncOf(func(_ js.Value, _ []js.Value) any { return nil }))

	addListener := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) >= 2 {
			listeners[args[0].String()] = append(listeners[args[0].String()], args[1])
		}
		return nil
	})

	// Fake BroadcastChannel delivering postMessage to other open channels on the same name.
	bcCtor := global.Get("Function").New("onPost", "onListen", `
return function FakeBroadcastChannel(name) {
  this.name = name;
  this.addEventListener = function(ev, fn) { if (ev === "message") onListen(name, fn); };
  this.postMessage = function(msg) { onPost(name, msg); };
  this.close = function() {};
};`).Invoke(
		js.FuncOf(func(_ js.Value, args []js.Value) any {
			if len(args) >= 2 && args[0].String() == "cashflux:erase" {
				env.broadcasts = append(env.broadcasts, args[1].String())
			}
			return nil
		}),
		js.FuncOf(func(_ js.Value, args []js.Value) any {
			if len(args) >= 2 && args[0].String() == "cashflux:erase" {
				bcListeners = append(bcListeners, args[1])
			}
			return nil
		}),
	)

	obj.Call("defineProperty", global, "localStorage", map[string]any{"configurable": true, "writable": true, "value": ls})
	obj.Call("defineProperty", global, "document", map[string]any{"configurable": true, "writable": true, "value": doc})
	obj.Call("defineProperty", global, "addEventListener", map[string]any{"configurable": true, "writable": true, "value": addListener})
	obj.Call("defineProperty", global, "BroadcastChannel", map[string]any{"configurable": true, "writable": true, "value": bcCtor})

	resetErase := browserdisk.ResetEraseForTest(func() { env.waited++ })
	t.Cleanup(func() {
		resetErase()
		restore := func(name string, desc js.Value) {
			if desc.Truthy() {
				obj.Call("defineProperty", global, name, desc)
			} else {
				global.Get("Reflect").Call("deleteProperty", global, name)
			}
		}
		restore("localStorage", origLS)
		restore("document", origDoc)
		restore("addEventListener", origAdd)
		restore("BroadcastChannel", origBC)
	})

	env.fireStorage = func(key, value string) {
		ev := global.Get("Object").New()
		ev.Set("key", key)
		ev.Set("newValue", value)
		for _, fn := range listeners["storage"] {
			fn.Invoke(ev)
		}
	}
	env.fireBroadcast = func(msg string) {
		ev := global.Get("Object").New()
		ev.Set("data", msg)
		for _, fn := range bcListeners {
			fn.Invoke(ev)
		}
	}
	return env
}

func initCleanBrowserStore(t *testing.T) {
	t.Helper()
	ensureIDB(t)
	browserstore.Init()
	if err := browserstore.InitError(); err != nil {
		t.Fatal(err)
	}
	clearMap := map[string]string{
		saved.DatasetKey:    "",
		saved.BackupKey:     "",
		saved.GenerationKey: "",
		saved.HeadKey:       "",
		saved.WorkspacesKey: "",
		saved.OwnerKey:      "",
	}
	for _, k := range browserstore.Keys() {
		clearMap[k] = ""
	}
	done := make(chan error, 1)
	browserstore.SetSecureBatch(clearMap, nil, func(err error) { done <- err })
	if err := <-done; err != nil {
		t.Fatalf("clean browserstore: %v", err)
	}
	if err := browserstore.ReopenSecure(); err != nil {
		t.Fatalf("ReopenSecure: %v", err)
	}
}

func openBrowserWindow(t *testing.T) (*appstate.App, *keep.Keeper, *device.Device) {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Store().Close() })
	place := keep.NewPlace(browserdisk.Disk{}, nil)
	keeper := keep.New(place, keep.Options{
		After: func(time.Duration, func()) func() { return func() {} },
	})
	home := device.New(app, device.Options{Drawer: place, Observers: []kernel.Observer{keeper}})
	if _, err := keeper.Open(t.Context(), home); err != nil {
		t.Fatalf("Open: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	browserdisk.Attach(ctx, keeper)
	return app, keeper, home
}

func TestKnownEraseViaStorageAndBroadcastStaysStoppedAfterMarkerGone(t *testing.T) {
	for _, via := range []string{"storage", "broadcast"} {
		t.Run(via, func(t *testing.T) {
			env := installEraseEnv(t)
			initCleanBrowserStore(t)
			app, keeper, _ := openBrowserWindow(t)
			if err := app.Store().PutEvent(domain.Event{ID: "draft", Name: "Draft"}); err != nil {
				t.Fatal(err)
			}
			keeper.Committed(t.Context(), kernel.Receipt{Command: "events.add"})
			if !keeper.Unsaved() {
				t.Fatal("expected Unsaved() = true before erase")
			}

			if via == "storage" {
				env.ls["cashflux:erase-in-progress"] = "ticket-123"
				env.fireStorage("cashflux:erase-in-progress", "ticket-123")
			} else {
				env.fireBroadcast("erase")
			}
			if env.waited != 1 {
				t.Errorf("leaveToWait called %d times, want 1", env.waited)
			}

			// Even after erase-device.html removes the localStorage marker, this window stays stopped for good.
			delete(env.ls, "cashflux:erase-in-progress")
			if keeper.Leave() || keeper.Unsaved() {
				t.Error("Leave()/Unsaved() must stay false after known erase")
			}
			if err := keeper.Save(t.Context()); !errors.Is(err, keep.ErrErased) {
				t.Errorf("Save after marker gone = %v, want ErrErased", err)
			}
			if err := (browserdisk.Disk{}).Write(t.Context(), map[string]string{saved.DatasetKey: "{}"}, nil); !errors.Is(err, keep.ErrErased) {
				t.Errorf("Disk.Write after marker gone = %v, want ErrErased", err)
			}
			if err := (browserdisk.Disk{}).Repair(t.Context(), map[string]string{saved.DatasetKey: "{}"}, keep.Contents{}, nil); !errors.Is(err, keep.ErrErased) {
				t.Errorf("Disk.Repair after marker gone = %v, want ErrErased", err)
			}
		})
	}
}

func TestErasingWindowBroadcastsAndDoesNotRedirectSelfToWait(t *testing.T) {
	env := installEraseEnv(t)
	initCleanBrowserStore(t)
	app, keeper, home := openBrowserWindow(t)
	if err := app.Store().PutEvent(domain.Event{ID: "one", Name: "One"}); err != nil {
		t.Fatal(err)
	}
	keeper.Committed(t.Context(), kernel.Receipt{Command: "events.add"})
	if err := keeper.Save(t.Context()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	books, err := home.Books(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Erase(t.Context(), books.List[0].Name); err != nil {
		t.Fatalf("Erase: %v", err)
	}
	if len(env.broadcasts) != 1 || env.broadcasts[0] != "erase" {
		t.Errorf("broadcasts = %v, want [erase]", env.broadcasts)
	}
	if env.waited != 0 {
		t.Errorf("erasing window redirected itself to #wait (%d times)", env.waited)
	}
	if keeper.Leave() || keeper.Unsaved() {
		t.Error("erasing window still warns on Leave()")
	}
	if err := keeper.Save(t.Context()); !errors.Is(err, keep.ErrErased) {
		t.Errorf("Save after Erase = %v, want ErrErased", err)
	}
}

// A window that slept during an erase and wakes up when the marker is already gone does NOT know that an
// erase happened: it writes nothing by itself, warns on closing, shows TroubleGone, and lets the person
// save the household again.
func TestWindowThatSleptPastEraseMarkerAsksInsteadOfStoppingSilently(t *testing.T) {
	env := installEraseEnv(t)
	initCleanBrowserStore(t)
	app, keeper, _ := openBrowserWindow(t)
	if err := app.Store().PutEvent(domain.Event{ID: "kept", Name: "Kept"}); err != nil {
		t.Fatal(err)
	}
	keeper.Committed(t.Context(), kernel.Receipt{Command: "events.add"})
	if err := keeper.Save(t.Context()); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Simulate an erase that completed while this tab slept: storage is now empty, and the marker is already gone.
	clearDone := make(chan error, 1)
	browserstore.SetSecureBatch(map[string]string{
		saved.DatasetKey: "", saved.GenerationKey: "", saved.HeadKey: "", saved.BackupKey: "", saved.WorkspacesKey: "",
	}, nil, func(err error) { clearDone <- err })
	if err := <-clearDone; err != nil {
		t.Fatalf("clear storage: %v", err)
	}
	if len(env.ls) != 0 {
		t.Fatalf("marker unexpectedly present: %v", env.ls)
	}

	// Window wakes up with a new unsaved change and tries to save.
	if err := app.Store().PutEvent(domain.Event{ID: "after-sleep", Name: "After sleep"}); err != nil {
		t.Fatal(err)
	}
	keeper.Committed(t.Context(), kernel.Receipt{Command: "events.add"})
	if err := keeper.Save(t.Context()); !errors.Is(err, keep.ErrGone) {
		t.Fatalf("Save after waking up to empty storage = %v, want ErrGone", err)
	}
	if got := keeper.Status(); got.State != settings.SavingStopped || got.Trouble != settings.TroubleGone {
		t.Fatalf("Status = %+v, want SavingStopped/TroubleGone", got)
	}
	if !keeper.Leave() || !keeper.Unsaved() {
		t.Error("slept window must warn on closing when TroubleGone is not copied")
	}
	if env.waited != 0 {
		t.Errorf("slept window redirected to #wait (%d times)", env.waited)
	}
	// Nothing was written by itself.
	if snap, err := browserstore.ReadSecureSnapshotContext(t.Context(), []string{saved.DatasetKey, saved.GenerationKey}, nil); err != nil {
		t.Fatal(err)
	} else if snap.Values[saved.DatasetKey] != "" || snap.Values[saved.GenerationKey] != "" {
		t.Fatalf("slept window wrote back by itself: %+v", snap.Values)
	}

	// Person chooses "Save it here again" -> household is restored to IndexedDB.
	if err := keeper.SaveAgain(t.Context()); err != nil {
		t.Fatalf("SaveAgain: %v", err)
	}
	if got := keeper.Status(); got.State != settings.SavingQuiet {
		t.Fatalf("Status after SaveAgain = %+v, want SavingQuiet", got)
	}
	if snap, err := browserstore.ReadSecureSnapshotContext(t.Context(), []string{saved.DatasetKey}, nil); err != nil {
		t.Fatal(err)
	} else if snap.Values[saved.DatasetKey] == "" {
		t.Fatal("SaveAgain did not restore household to IndexedDB")
	}
}

func clearIDBStore(t *testing.T, dbName, storeName string) {
	t.Helper()
	promise := js.Global().Get("Function").New("dbName", "storeName", `
return new Promise((resolve, reject) => {
  const req = indexedDB.open(dbName, 1);
  req.onerror = () => reject(req.error);
  req.onsuccess = () => {
    const db = req.result;
    const tx = db.transaction(storeName, "readwrite");
    tx.objectStore(storeName).clear();
    tx.oncomplete = () => { db.close(); resolve(); };
    tx.onabort = () => { db.close(); reject(tx.error || new Error("aborted")); };
  };
});`).Invoke(dbName, storeName)
	done := make(chan error, 1)
	okFn := js.FuncOf(func(_ js.Value, _ []js.Value) any { done <- nil; return nil })
	badFn := js.FuncOf(func(_ js.Value, _ []js.Value) any { done <- errors.New("clearIDBStore failed"); return nil })
	defer okFn.Release()
	defer badFn.Release()
	promise.Call("then", okFn, badFn)
	if err := <-done; err != nil {
		t.Fatalf("clearIDBStore(%q, %q): %v", dbName, storeName, err)
	}
}

func countIDBKeys(t *testing.T, dbName, storeName string) int {
	t.Helper()
	promise := js.Global().Get("Function").New("dbName", "storeName", `
return new Promise((resolve, reject) => {
  const req = indexedDB.open(dbName, 1);
  req.onerror = () => reject(req.error);
  req.onsuccess = () => {
    const db = req.result;
    const tx = db.transaction(storeName, "readonly");
    const r = tx.objectStore(storeName).getAllKeys();
    r.onsuccess = () => { db.close(); resolve(r.result.length); };
    r.onerror = () => { db.close(); reject(r.error); };
  };
});`).Invoke(dbName, storeName)
	done := make(chan struct {
		n   int
		err error
	}, 1)
	okFn := js.FuncOf(func(_ js.Value, args []js.Value) any {
		done <- struct {
			n   int
			err error
		}{n: args[0].Int()}
		return nil
	})
	badFn := js.FuncOf(func(_ js.Value, _ []js.Value) any {
		done <- struct {
			n   int
			err error
		}{err: errors.New("countIDBKeys failed")}
		return nil
	})
	defer okFn.Release()
	defer badFn.Release()
	promise.Call("then", okFn, badFn)
	res := <-done
	if res.err != nil {
		t.Fatalf("countIDBKeys(%q, %q): %v", dbName, storeName, res.err)
	}
	return res.n
}

func defaultKeyDBName(t *testing.T) string {
	t.Helper()
	scope := keyring.LocalScope("")
	raw, err := json.Marshal([]string{scope.ServerID, scope.AccountID, "legacy-browser-profile"})
	if err != nil {
		t.Fatal(err)
	}
	return "cashflux-atrest-keys-v1:" + base64.RawURLEncoding.EncodeToString(raw)
}

// With a passcode set:
//   - If the browser clears all storage (including the wrapped key store), SaveAgain must refuse without
//     writing ciphertext nobody can unwrap on reload, keeping TroubleGone and the Download copy available.
//   - If only cashflux-kv is cleared while the key store remains, SaveAgain writes the household again and
//     a new window unlocks with the passcode and opens it.
func TestBrowserDiskSaveAgainWithPasscodeWhenStorageRemoved(t *testing.T) {
	const pin = "cashflux77"
	keyDB := defaultKeyDBName(t)

	t.Run("all storage including wrapped keys removed", func(t *testing.T) {
		_ = installEraseEnv(t)
		initCleanBrowserStore(t)
		t.Cleanup(func() {
			clearIDBStore(t, "cashflux-kv", "kv")
			clearIDBStore(t, keyDB, "keys")
			_ = browserstore.ReopenSecure()
		})

		lockDone := make(chan error, 1)
		browserstore.EnableAppLockSecure(pin, func(err error) { lockDone <- err })
		if err := <-lockDone; err != nil {
			t.Fatalf("EnableAppLockSecure: %v", err)
		}
		app, keeper, _ := openBrowserWindow(t)
		if err := app.Store().PutEvent(domain.Event{ID: "secret-event", Name: "Secret Event"}); err != nil {
			t.Fatal(err)
		}
		keeper.Committed(t.Context(), kernel.Receipt{Command: "events.add"})
		if err := keeper.Save(t.Context()); err != nil {
			t.Fatalf("initial Save: %v", err)
		}

		// Browser clears BOTH the data store and the key store while the window stays open.
		clearIDBStore(t, "cashflux-kv", "kv")
		clearIDBStore(t, keyDB, "keys")

		if err := app.Store().PutEvent(domain.Event{ID: "unsaved", Name: "Unsaved"}); err != nil {
			t.Fatal(err)
		}
		keeper.Committed(t.Context(), kernel.Receipt{Command: "events.add"})
		// Window checks storage (Elsewhere) and sees the saved household vanished -> TroubleGone.
		if err := keeper.Elsewhere(t.Context()); !errors.Is(err, keep.ErrGone) {
			t.Fatalf("Elsewhere after full eviction = %v, want ErrGone", err)
		}
		if got := keeper.Status(); got.State != settings.SavingStopped || got.Trouble != settings.TroubleGone {
			t.Fatalf("Status = %+v, want SavingStopped/TroubleGone", got)
		}

		// SaveAgain MUST refuse because the wrapped key records are gone, and MUST write zero keys.
		err := keeper.SaveAgain(t.Context())
		if !errors.Is(err, atrest.ErrKeyStateChanged) {
			t.Fatalf("SaveAgain with missing key records = %v, want ErrKeyStateChanged", err)
		}
		if n := countIDBKeys(t, "cashflux-kv", "kv"); n != 0 {
			t.Fatalf("SaveAgain wrote %d records with missing keys, want 0", n)
		}
		if got := keeper.Status(); got.State != settings.SavingStopped || got.Trouble != settings.TroubleGone {
			t.Fatalf("Status after refused SaveAgain = %+v, want SavingStopped/TroubleGone", got)
		}
		file, _, copyErr := keeper.Copy(t.Context())
		if copyErr != nil || !strings.Contains(string(file.Data), "Secret Event") || !strings.Contains(string(file.Data), "Unsaved") {
			t.Fatalf("Copy after refused SaveAgain failed or lost data: err=%v", copyErr)
		}
	})

	t.Run("only kv cleared while wrapped keys remain", func(t *testing.T) {
		_ = installEraseEnv(t)
		initCleanBrowserStore(t)
		t.Cleanup(func() {
			clearIDBStore(t, "cashflux-kv", "kv")
			clearIDBStore(t, keyDB, "keys")
			_ = browserstore.ReopenSecure()
		})

		lockDone := make(chan error, 1)
		browserstore.EnableAppLockSecure(pin, func(err error) { lockDone <- err })
		if err := <-lockDone; err != nil {
			t.Fatalf("EnableAppLockSecure: %v", err)
		}
		app, keeper, _ := openBrowserWindow(t)
		if err := app.Store().PutEvent(domain.Event{ID: "kept-event", Name: "Kept Event"}); err != nil {
			t.Fatal(err)
		}
		keeper.Committed(t.Context(), kernel.Receipt{Command: "events.add"})
		if err := keeper.Save(t.Context()); err != nil {
			t.Fatalf("initial Save: %v", err)
		}

		// Clear only cashflux-kv; key store still holds the passcode-wrapped key.
		clearIDBStore(t, "cashflux-kv", "kv")

		if err := app.Store().PutEvent(domain.Event{ID: "after-clear", Name: "After Clear"}); err != nil {
			t.Fatal(err)
		}
		keeper.Committed(t.Context(), kernel.Receipt{Command: "events.add"})
		if err := keeper.Save(t.Context()); !errors.Is(err, keep.ErrGone) {
			t.Fatalf("Save after kv eviction = %v, want ErrGone", err)
		}
		if err := keeper.SaveAgain(t.Context()); err != nil {
			t.Fatalf("SaveAgain with intact key store = %v, want nil", err)
		}

		// Simulate a fresh window reload: must require the passcode and then open the saved household.
		if err := browserstore.ReopenSecure(); err != nil {
			t.Fatalf("ReopenSecure: %v", err)
		}
		if !errors.Is(browserstore.InitError(), atrest.ErrLocked) {
			t.Fatalf("InitError after ReopenSecure = %v, want ErrLocked", browserstore.InitError())
		}
		if err := browserstore.UnlockSecure(pin); err != nil {
			t.Fatalf("UnlockSecure(pin): %v", err)
		}
		freshApp, err := appstate.New(io.Discard, false)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = freshApp.Store().Close() })
		freshPlace := keep.NewPlace(browserdisk.Disk{}, nil)
		freshKeeper := keep.New(freshPlace, keep.Options{
			After: func(time.Duration, func()) func() { return func() {} },
		})
		freshHome := device.New(freshApp, device.Options{Drawer: freshPlace, Observers: []kernel.Observer{freshKeeper}})
		opened, err := freshKeeper.Open(t.Context(), freshHome)
		if err != nil || !opened {
			t.Fatalf("fresh Open = (%v, %v), want (true, nil)", opened, err)
		}
		ds, err := freshApp.Store().Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, ev := range ds.Events {
			if ev.ID == "kept-event" {
				found = true
			}
		}
		if !found {
			t.Fatalf("reloaded household missing kept-event: %+v", ds.Events)
		}
	})
}

// installForceCloseIDB wraps indexedDB.open so tests can simulate real browser site-data clearing
// (Chromium Storage.clearDataForOrigin / "Clear browsing data"): the browser deletes the database's
// contents AND force-closes every open IDBDatabase connection (firing onclose and making any
// subsequent .transaction(...) throw InvalidStateError: The database connection is closing).
func installForceCloseIDB(t *testing.T) (forceClear func(dbName, storeName string)) {
	t.Helper()
	ensureIDB(t)
	global := js.Global()
	origIDB := global.Get("indexedDB")
	// Wrap indexedDB.open so every opened IDBDatabase handle is tracked and can be force-closed
	// cleanly for both real and fake IDB implementations.
	wrappedIDB := global.Get("Function").New("orig", `
const handles = new Map();
function track(name, db) {
  if (!db || db.__cfTracked) return;
  db.__cfTracked = true;
  db.__cfClosed = false;
  const origTx = db.transaction.bind(db);
  db.transaction = function(...args) {
    if (db.__cfClosed) {
      throw new DOMException("The database connection is closing.", "InvalidStateError");
    }
    return origTx(...args);
  };
  const list = handles.get(name) || [];
  list.push(db);
  handles.set(name, list);
}
return {
  open(name, version) {
    const req = orig.open(name, version);
    const origDesc = Object.getOwnPropertyDescriptor(req, "onsuccess") ||
      (Object.getPrototypeOf(req) && Object.getOwnPropertyDescriptor(Object.getPrototypeOf(req), "onsuccess"));
    let userFn = null;
    const invoke = function(ev) {
      track(name, req.result);
      if (userFn) return userFn.call(this, ev);
    };
    if (origDesc && origDesc.set) {
      Object.defineProperty(req, "onsuccess", {
        configurable: true,
        get() { return userFn; },
        set(fn) { userFn = fn; origDesc.set.call(req, invoke); },
      });
    } else {
      Object.defineProperty(req, "onsuccess", {
        configurable: true,
        get() { return invoke; },
        set(fn) { userFn = fn; },
      });
    }
    return req;
  },
  deleteDatabase(name) { return orig.deleteDatabase(name); },
  forceClose(name) {
    const list = handles.get(name) || [];
    handles.set(name, []);
    for (const db of list) {
      db.__cfClosed = true;
      if (typeof db.onclose === "function") {
        try { db.onclose({ type: "close", target: db }); } catch {}
      }
    }
    return list.length;
  },
};`).Invoke(origIDB)
	global.Set("indexedDB", wrappedIDB)
	t.Cleanup(func() { global.Set("indexedDB", origIDB) })

	return func(dbName, storeName string) {
		clearIDBStore(t, dbName, storeName)
		wrappedIDB.Call("forceClose", dbName)
	}
}

// When a person clears browser site data while CashFlux is open, the browser both clears the
// IndexedDB stores AND force-closes every open IDBDatabase handle (InvalidStateError on any
// subsequent transaction). CashFlux must reopen the database, report TroubleGone (not TroubleRefused),
// and — when no passcode is set — let "Save it here again" save cleanly under a new device key so
// reloading keeps the household. When a passcode IS set, SaveAgain must still refuse without writing.
func TestBrowserDiskWhenBrowserClearsAndClosesDatabases(t *testing.T) {
	keyDB := defaultKeyDBName(t)

	t.Run("without passcode: TroubleGone then SaveAgain saves and survives reload", func(t *testing.T) {
		_ = installEraseEnv(t)
		forceClear := installForceCloseIDB(t)
		initCleanBrowserStore(t)
		if err := browserstore.ReopenSecure(); err != nil {
			t.Fatalf("ReopenSecure: %v", err)
		}
		t.Cleanup(func() {
			clearIDBStore(t, "cashflux-kv", "kv")
			clearIDBStore(t, keyDB, "keys")
			_ = browserstore.ReopenSecure()
		})

		app, keeper, _ := openBrowserWindow(t)
		if err := app.Store().PutEvent(domain.Event{ID: "before-clear", Name: "Before Clear"}); err != nil {
			t.Fatal(err)
		}
		keeper.Committed(t.Context(), kernel.Receipt{Command: "events.add"})
		if err := keeper.Save(t.Context()); err != nil {
			t.Fatalf("initial Save: %v", err)
		}

		// Simulate real browser "Clear site data": clear stores AND force-close live handles.
		forceClear("cashflux-kv", "kv")
		forceClear(keyDB, "keys")

		if err := app.Store().PutEvent(domain.Event{ID: "after-clear", Name: "After Clear"}); err != nil {
			t.Fatal(err)
		}
		keeper.Committed(t.Context(), kernel.Receipt{Command: "events.add"})
		if err := keeper.Save(t.Context()); !errors.Is(err, keep.ErrGone) {
			t.Fatalf("Save after browser cleared and closed DBs = %v, want ErrGone", err)
		}
		if got := keeper.Status(); got.State != settings.SavingStopped || got.Trouble != settings.TroubleGone {
			t.Fatalf("Status = %+v, want SavingStopped/TroubleGone", got)
		}

		// Person clicks "Save it here again" -> re-initializes device key on empty store and saves.
		if err := keeper.SaveAgain(t.Context()); err != nil {
			t.Fatalf("SaveAgain without passcode = %v, want nil", err)
		}
		if got := keeper.Status(); got.State != settings.SavingQuiet {
			t.Fatalf("Status after SaveAgain = %+v, want SavingQuiet", got)
		}

		// Fresh reload opens the new device key and recovers BOTH events.
		if err := browserstore.ReopenSecure(); err != nil {
			t.Fatalf("ReopenSecure after SaveAgain: %v", err)
		}
		freshApp, err := appstate.New(io.Discard, false)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = freshApp.Store().Close() })
		freshPlace := keep.NewPlace(browserdisk.Disk{}, nil)
		freshKeeper := keep.New(freshPlace, keep.Options{
			After: func(time.Duration, func()) func() { return func() {} },
		})
		freshHome := device.New(freshApp, device.Options{Drawer: freshPlace, Observers: []kernel.Observer{freshKeeper}})
		if opened, err := freshKeeper.Open(t.Context(), freshHome); err != nil || !opened {
			t.Fatalf("fresh Open = (%v, %v), want (true, nil)", opened, err)
		}
		ds, err := freshApp.Store().Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		gotIDs := map[string]bool{}
		for _, ev := range ds.Events {
			gotIDs[ev.ID] = true
		}
		if !gotIDs["before-clear"] || !gotIDs["after-clear"] {
			t.Fatalf("reloaded household missing events: got %v", gotIDs)
		}
	})

	t.Run("with passcode: TroubleGone and SaveAgain still refuses without writing", func(t *testing.T) {
		const pin = "cashflux77"
		_ = installEraseEnv(t)
		forceClear := installForceCloseIDB(t)
		initCleanBrowserStore(t)
		if err := browserstore.ReopenSecure(); err != nil {
			t.Fatalf("ReopenSecure: %v", err)
		}
		t.Cleanup(func() {
			clearIDBStore(t, "cashflux-kv", "kv")
			clearIDBStore(t, keyDB, "keys")
			_ = browserstore.ReopenSecure()
		})

		lockDone := make(chan error, 1)
		browserstore.EnableAppLockSecure(pin, func(err error) { lockDone <- err })
		if err := <-lockDone; err != nil {
			t.Fatalf("EnableAppLockSecure: %v", err)
		}
		app, keeper, _ := openBrowserWindow(t)
		if err := app.Store().PutEvent(domain.Event{ID: "locked-before", Name: "Locked Before"}); err != nil {
			t.Fatal(err)
		}
		keeper.Committed(t.Context(), kernel.Receipt{Command: "events.add"})
		if err := keeper.Save(t.Context()); err != nil {
			t.Fatalf("initial Save: %v", err)
		}

		forceClear("cashflux-kv", "kv")
		forceClear(keyDB, "keys")

		if err := app.Store().PutEvent(domain.Event{ID: "locked-after", Name: "Locked After"}); err != nil {
			t.Fatal(err)
		}
		keeper.Committed(t.Context(), kernel.Receipt{Command: "events.add"})
		if err := keeper.Save(t.Context()); !errors.Is(err, keep.ErrGone) {
			t.Fatalf("Save after browser cleared and closed DBs (passcode) = %v, want ErrGone", err)
		}
		if got := keeper.Status(); got.State != settings.SavingStopped || got.Trouble != settings.TroubleGone {
			t.Fatalf("Status = %+v, want SavingStopped/TroubleGone", got)
		}
		if err := keeper.SaveAgain(t.Context()); !errors.Is(err, atrest.ErrKeyStateChanged) {
			t.Fatalf("SaveAgain with passcode and cleared keys = %v, want ErrKeyStateChanged", err)
		}
		if n := countIDBKeys(t, "cashflux-kv", "kv"); n != 0 {
			t.Fatalf("SaveAgain wrote %d keys with passcode cleared, want 0", n)
		}
	})
}
