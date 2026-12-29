// SPDX-License-Identifier: MIT

//go:build js && wasm

package idbwait

import (
	"context"
	"errors"
	"os"
	"syscall/js"
	"testing"
	"time"
)

func fakeIDB(t *testing.T) {
	t.Helper()
	if !js.Global().Get("__fakeIDB").Truthy() {
		script, err := os.ReadFile("../localdb/testdata/fake_indexeddb.js")
		if err != nil {
			t.Fatal(err)
		}
		js.Global().Call("eval", string(script))
	}
	js.Global().Get("__fakeIDB").Call("reset")
}

func TestOpenUnavailableAndThrownAndError(t *testing.T) {
	global := js.Global()
	orig := global.Get("indexedDB")
	t.Cleanup(func() { global.Set("indexedDB", orig) })

	global.Set("indexedDB", js.Undefined())
	if _, err := Open(t.Context(), "test-db", 1, "s"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("absent indexedDB = %v, want ErrUnavailable", err)
	}

	global.Set("indexedDB", global.Get("Function").New(`return {open(){ throw new DOMException("blocked", "SecurityError"); }}`).Invoke())
	if _, err := Open(t.Context(), "test-db", 1, "s"); !errors.Is(err, ErrOpenThrown) {
		t.Fatalf("sync throw = %v, want ErrOpenThrown", err)
	}

	global.Set("indexedDB", global.Get("Function").New(`return {open(){
		const req = {};
		setTimeout(() => { req.error = new DOMException("denied", "UnknownError"); if (req.onerror) req.onerror({ target: req }); }, 0);
		return req;
	}}`).Invoke())
	if _, err := Open(t.Context(), "test-db", 1, "s"); !errors.Is(err, ErrOpenFailed) {
		t.Fatalf("async onerror = %v, want ErrOpenFailed", err)
	}
}

func TestOpenTimeoutClosesLateDatabase(t *testing.T) {
	global := js.Global()
	orig := global.Get("indexedDB")
	t.Cleanup(func() { global.Set("indexedDB", orig); global.Delete("__idbwaitLateDB") })
	global.Set("indexedDB", global.Get("Function").New(`return {open(){
		const req = {};
		const db = { closed: false, close() { this.closed = true; } };
		globalThis.__idbwaitLateDB = db;
		setTimeout(() => { req.result = db; if (req.onsuccess) req.onsuccess({ target: req }); }, 60);
		return req;
	}}`).Invoke())

	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
	defer cancel()
	if _, err := Open(ctx, "late-db", 1, "s"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("stalled open = %v, want DeadlineExceeded", err)
	}
	deadline := time.Now().Add(time.Second)
	for !global.Get("__idbwaitLateDB").Get("closed").Bool() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !global.Get("__idbwaitLateDB").Get("closed").Bool() {
		t.Fatal("late database open was not closed after timeout")
	}
}

func TestTransactionSyncPanicRunsOnDone(t *testing.T) {
	fakeDB := js.Global().Get("Function").New(`return {
		transaction() { throw new DOMException("missing", "NotFoundError"); }
	}`).Invoke()
	doneCalled := false
	err := Transaction(t.Context(), TxOpts{
		DB: fakeDB, Store: "s", Mode: "readonly",
		OnDone: func() { doneCalled = true },
	}, func(*Tx) {})
	if err == nil {
		t.Fatal("expected error when db.transaction throws")
	}
	if !doneCalled {
		t.Fatal("OnDone did not run after synchronous transaction throw")
	}
}

func TestTransactionReadWriteAndTimeoutModes(t *testing.T) {
	fakeIDB(t)
	db, err := Open(t.Context(), "idbwait-test", 1, "kv")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Call("close")

	if err := Transaction(t.Context(), TxOpts{
		DB: db, Store: "kv", Mode: "readwrite", Durability: "strict", WaitCommit: true,
	}, func(tx *Tx) {
		if tx.Claim() {
			tx.Store.Call("put", "hello", "k1")
		}
	}); err != nil {
		t.Fatalf("put failed: %v", err)
	}

	var got string
	if err := Transaction(t.Context(), TxOpts{
		DB: db, Store: "kv", Mode: "readonly",
	}, func(tx *Tx) {
		req := tx.Store.Call("get", "k1")
		req.Set("onsuccess", tx.On(func(js.Value, []js.Value) {
			if tx.Claim() {
				got = req.Get("result").String()
			}
		}))
	}); err != nil || got != "hello" {
		t.Fatalf("read = (%q, %v), want (hello, nil)", got, err)
	}

	// WaitCommit=false calls OnTimeout and returns DeadlineExceeded.
	stalledDB := js.Global().Get("Function").New("db", `return new Proxy(db, {
		get(target, key) {
			if (key !== "transaction") return Reflect.get(target, key);
			return (...args) => { const tx = target.transaction(...args); tx._step = () => {}; return tx; };
		}
	});`).Invoke(db)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	timedOut := false
	err = Transaction(ctx, TxOpts{
		DB: stalledDB, Store: "kv", Mode: "readwrite", WaitCommit: false,
		OnTimeout: func(error) { timedOut = true },
	}, func(tx *Tx) {
		tx.Store.Call("put", "nope", "k1")
	})
	if !errors.Is(err, context.DeadlineExceeded) || !timedOut {
		t.Fatalf("stalled WaitCommit=false = (%v, timedOut=%v), want (DeadlineExceeded, true)", err, timedOut)
	}
}
