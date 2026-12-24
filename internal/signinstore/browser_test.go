// SPDX-License-Identifier: MIT

//go:build js && wasm

package signinstore_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/signinstore"
)

// browser gives Node what a browser has.
func browser(t *testing.T) js.Value {
	t.Helper()
	if !js.Global().Get("__fakeIDB").Truthy() {
		script, err := os.ReadFile("../localdb/testdata/fake_indexeddb.js")
		if err != nil {
			t.Fatal(err)
		}
		js.Global().Call("eval", string(script))
	}
	fake := js.Global().Get("__fakeIDB")
	fake.Call("reset")
	return fake
}

func TestTheBrowserKeepsTheSignIn(t *testing.T) {
	fake := browser(t)
	k := signinstore.NewKeeper()
	first := mustReplace(t, k, 0, signedIn(madeUp))
	if got := mustRead(t, signinstore.NewKeeper()); got.Secret.Open() != madeUp || got.N != first.N || got.Account != first.Account {
		t.Fatalf("another tab reads %+v", got)
	}
	stored := fake.Call("dump", "cashflux-sign-in").String()
	if !strings.Contains(stored, "sealed") || strings.Contains(stored, madeUp) || strings.Contains(stored, "priya") {
		t.Errorf("stored: %s", stored)
	}
	second := mustReplace(t, signinstore.NewKeeper(), first.N, signedIn("two"))
	if _, err := k.Replace(t.Context(), first.N, signedIn("late")); !errors.Is(err, connection.ErrMoved) {
		t.Errorf("an older record: %v", err)
	}

	fake.Call("failNextWrite", "QuotaExceededError")
	if _, err := k.Replace(t.Context(), second.N, connection.Record{}); err == nil || errors.Is(err, connection.ErrMoved) || !strings.Contains(err.Error(), "QuotaExceededError") {
		t.Errorf("a full disk: %v", err)
	}
	if got := mustRead(t, k); got.N != second.N || got.Secret.Open() != "two" {
		t.Errorf("after the full disk: %+v", got)
	}
	fake.Call("failNextOpen", "UnknownError")
	if _, err := k.Read(t.Context()); err == nil {
		t.Error("a database that does not open counts as no sign-in")
	}
}

// A browser that forgets its keys signs nobody in with what is left, and takes the next sign-in.
func TestTheBrowserForgetsItsKeys(t *testing.T) {
	fake := browser(t)
	k := signinstore.NewKeeper()
	first := mustReplace(t, k, 0, signedIn(madeUp))
	raw := js.Global().Get("JSON").Call("parse", fake.Call("dump", "cashflux-sign-in")).Get("sign-in").Index(0).Index(1)
	fake.Call("reset")
	put(t, raw)
	if got := mustRead(t, k); got.N != first.N || got.SignIn != "" {
		t.Fatalf("got %+v", got)
	}
	mustReplace(t, k, first.N, signedIn("again"))
	if got := mustRead(t, k); got.Secret.Open() != "again" {
		t.Errorf("after signing in again: %+v", got)
	}
}

// put stores a row the way the package does.
func put(t *testing.T, raw js.Value) {
	t.Helper()
	request := js.Global().Get("indexedDB").Call("open", "cashflux-sign-in", 1)
	done := make(chan struct{})
	upgrade := js.FuncOf(func(js.Value, []js.Value) any {
		request.Get("result").Call("createObjectStore", "sign-in")
		return nil
	})
	defer upgrade.Release()
	complete := js.FuncOf(func(js.Value, []js.Value) any { close(done); return nil })
	defer complete.Release()
	opened := js.FuncOf(func(js.Value, []js.Value) any {
		tx := request.Get("result").Call("transaction", "sign-in", "readwrite")
		tx.Set("oncomplete", complete)
		tx.Call("objectStore", "sign-in").Call("put", raw, "current")
		return nil
	})
	defer opened.Release()
	request.Set("onupgradeneeded", upgrade)
	request.Set("onsuccess", opened)
	<-done
}

// locks makes the locks of a browser, which hand a lock on in the order of asking.
const locks = `(() => {
	const last = new Map();
	return {request(name, options, granted) {
		const before = last.get(name) ?? Promise.resolve();
		let gone = false;
		const stopped = new Promise((_, reject) => options.signal.addEventListener("abort", () => { gone = true; reject(options.signal.reason); }));
		stopped.catch(() => {});
		const mine = Promise.race([before, stopped]).then(() => { if (gone) throw options.signal.reason; return granted({name}); });
		last.set(name, Promise.allSettled([before, mine]));
		return mine;
	}};
})()`

func navigator(t *testing.T, locks js.Value) {
	t.Helper()
	object := js.Global().Get("Object")
	before := object.Call("getOwnPropertyDescriptor", js.Global(), "navigator")
	object.Call("defineProperty", js.Global(), "navigator", map[string]any{"value": map[string]any{"locks": locks}, "configurable": true})
	t.Cleanup(func() {
		if before.IsUndefined() {
			js.Global().Delete("navigator")
			return
		}
		object.Call("defineProperty", js.Global(), "navigator", before)
	})
}

func TestTurns(t *testing.T) {
	navigator(t, js.Global().Call("eval", locks))
	first, err := signinstore.Turn{}.Take(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// Somebody who does not wait any more is not in the way of the next one.
	ctx, stop := context.WithCancel(t.Context())
	gaveUp := make(chan error)
	go func() { _, err := signinstore.Turn{}.Take(ctx); gaveUp <- err }()
	time.Sleep(10 * time.Millisecond)
	stop()
	if err := <-gaveUp; !errors.Is(err, context.Canceled) {
		t.Errorf("after giving up: %v", err)
	}
	if _, err := (signinstore.Turn{}).Take(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("without waiting at all: %v", err)
	}
	next := make(chan func())
	go func() {
		release, err := signinstore.Turn{}.Take(t.Context())
		if err != nil {
			t.Error(err)
		}
		next <- release
	}()
	select {
	case <-next:
		t.Fatal("two have the turn")
	case <-time.After(30 * time.Millisecond):
	}
	first()
	select {
	case release := <-next:
		release()
	case <-time.After(5 * time.Second):
		t.Fatal("nobody gets the turn")
	}
}

func TestTurnsThatTheBrowserRefuses(t *testing.T) {
	navigator(t, js.Global().Call("eval", `({request: () => Promise.reject(new DOMException("no", "SecurityError"))})`))
	if _, err := (signinstore.Turn{}).Take(t.Context()); err == nil || !strings.Contains(err.Error(), "SecurityError") {
		t.Errorf("refused: %v", err)
	}
	navigator(t, js.Undefined())
	release, err := signinstore.Turn{}.Take(t.Context())
	if err != nil {
		t.Fatalf("without locks: %v", err)
	}
	release()
}

func TestNewsBetweenTabs(t *testing.T) {
	heard := make(chan string, 4)
	tell, stop := signinstore.Tabs(func() { heard <- "first" })
	defer stop()
	_, stopOther := signinstore.Tabs(func() { heard <- "second" })
	defer stopOther()
	tell()
	select {
	case who := <-heard:
		if who != "second" {
			t.Errorf("the %s tab heard it", who)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no tab heard it")
	}
	select {
	case who := <-heard:
		t.Errorf("the %s tab heard it too", who)
	case <-time.After(30 * time.Millisecond):
	}
}
