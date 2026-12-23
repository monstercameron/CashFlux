// SPDX-License-Identifier: MIT

//go:build js && wasm

package browserdisk_test

import (
	"context"
	"errors"
	"io"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/keep/browserdisk"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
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
