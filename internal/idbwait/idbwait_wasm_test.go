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

func TestWorkPanicAfterWriteAbortsAndKeepsCallbacksUntilAbort(t *testing.T) {
	fakeIDB(t)
	db, err := Open(t.Context(), "idbwait-panic", 1, "kv")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Call("close")

	doneCount := 0
	doneCh := make(chan struct{}, 2)
	err = Transaction(t.Context(), TxOpts{
		DB: db, Store: "kv", Mode: "readwrite", Durability: "strict", WaitCommit: true,
		OnDone: func() {
			doneCount++
			doneCh <- struct{}{}
		},
	}, func(tx *Tx) {
		tx.Store.Call("put", "must-not-commit", "k-panic")
		req := tx.Store.Call("get", "k-panic")
		req.Set("onsuccess", tx.On(func(js.Value, []js.Value) {}))
		panic("boom after put")
	})
	if err == nil {
		t.Fatal("expected error when work panics")
	}
	select {
	case <-doneCh:
	case <-time.After(time.Second):
		t.Fatal("OnDone did not run after aborted panic transaction")
	}
	// Let any queued abort/complete timers drain to catch call-of-released-function crashes.
	time.Sleep(40 * time.Millisecond)
	if doneCount != 1 {
		t.Fatalf("OnDone count = %d, want 1", doneCount)
	}

	var leaked bool
	if err := Transaction(t.Context(), TxOpts{
		DB: db, Store: "kv", Mode: "readonly",
	}, func(tx *Tx) {
		req := tx.Store.Call("get", "k-panic")
		req.Set("onsuccess", tx.On(func(js.Value, []js.Value) {
			leaked = !req.Get("result").IsUndefined()
		}))
	}); err != nil {
		t.Fatalf("verification read failed: %v", err)
	}
	if leaked {
		t.Fatal("write issued before work panic was committed to IndexedDB despite returning an error")
	}
}

func TestTxOnPanicAfterWriteAbortsAndRollsBack(t *testing.T) {
	fakeIDB(t)
	db, err := Open(t.Context(), "idbwait-on-panic", 1, "kv")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Call("close")

	doneCount := 0
	doneCh := make(chan struct{}, 2)
	err = Transaction(t.Context(), TxOpts{
		DB: db, Store: "kv", Mode: "readwrite", Durability: "strict", WaitCommit: true,
		OnDone: func() {
			doneCount++
			doneCh <- struct{}{}
		},
	}, func(tx *Tx) {
		req := tx.Store.Call("get", "k-on-panic")
		req.Set("onsuccess", tx.On(func(js.Value, []js.Value) {
			if tx.Claim() {
				tx.Store.Call("put", "must-not-commit", "k-on-panic")
				panic("boom inside callback")
			}
		}))
	})
	if err == nil {
		t.Fatal("expected error when tx.On callback panics")
	}
	select {
	case <-doneCh:
	case <-time.After(time.Second):
		t.Fatal("OnDone did not run after tx.On panic abort")
	}
	time.Sleep(30 * time.Millisecond)
	if doneCount != 1 {
		t.Fatalf("OnDone count = %d, want 1", doneCount)
	}
	var leaked bool
	if err := Transaction(t.Context(), TxOpts{
		DB: db, Store: "kv", Mode: "readonly",
	}, func(tx *Tx) {
		req := tx.Store.Call("get", "k-on-panic")
		req.Set("onsuccess", tx.On(func(js.Value, []js.Value) {
			leaked = !req.Get("result").IsUndefined()
		}))
	}); err != nil {
		t.Fatalf("verification read failed: %v", err)
	}
	if leaked {
		t.Fatal("write issued before tx.On panic was committed to IndexedDB")
	}
}

func TestRequestErrorEventBeforeAbortAndPreventDefault(t *testing.T) {
	t.Run("error before abort with FailOnErrorEvent true and false", func(t *testing.T) {
		for _, failOnErr := range []bool{false, true} {
			fakeDB := js.Global().Get("Function").New(`return {
				transaction() {
					const tx = {
						error: null,
						objectStore() { return { put() {} }; },
						abort() {}
					};
					setTimeout(() => {
						const err = new DOMException("disk full", "QuotaExceededError");
						if (tx.onerror) tx.onerror({ target: { error: err } });
						setTimeout(() => {
							if (tx.onabort) tx.onabort({ target: tx });
						}, 5);
					}, 0);
					return tx;
				}
			}`).Invoke()
			var gotEvent, gotCause string
			err := Transaction(t.Context(), TxOpts{
				DB: fakeDB, Store: "kv", Mode: "readwrite", FailOnErrorEvent: failOnErr,
				MapError: func(cause js.Value, _ any, event string) error {
					gotEvent, gotCause = event, ValueReason(cause)
					return errors.New(event + ":" + gotCause)
				},
			}, func(tx *Tx) {
				tx.Store.Call("put", "v", "k")
			})
			wantEvent := "abort"
			if failOnErr {
				wantEvent = "error"
			}
			if err == nil || gotEvent != wantEvent || gotCause != "QuotaExceededError" {
				t.Fatalf("failOnErr=%v: err=%v event=%q cause=%q, want (%q, QuotaExceededError)", failOnErr, err, gotEvent, gotCause, wantEvent)
			}
		}
	})

	t.Run("error followed by complete respects FailOnErrorEvent", func(t *testing.T) {
		for _, failOnErr := range []bool{false, true} {
			fakeDB := js.Global().Get("Function").New(`return {
				transaction() {
					const tx = {
						error: null,
						objectStore() { return { put() {} }; },
						abort() {}
					};
					setTimeout(() => {
						const err = new DOMException("constraint", "ConstraintError");
						if (tx.onerror) tx.onerror({ target: { error: err } });
						setTimeout(() => {
							if (tx.oncomplete) tx.oncomplete({ target: tx });
						}, 5);
					}, 0);
					return tx;
				}
			}`).Invoke()
			err := Transaction(t.Context(), TxOpts{
				DB: fakeDB, Store: "kv", Mode: "readwrite", FailOnErrorEvent: failOnErr,
			}, func(tx *Tx) {
				tx.Store.Call("put", "v", "k")
			})
			if failOnErr && err == nil {
				t.Fatal("FailOnErrorEvent=true: expected error even when tx later completed")
			}
			if !failOnErr && err != nil {
				t.Fatalf("FailOnErrorEvent=false: got unexpected error %v on complete", err)
			}
		}
	})
}

func TestTransactionWaitCommitAndQueueContentionAndClosedDB(t *testing.T) {
	t.Run("WaitCommit waits during slow commit after Claim", func(t *testing.T) {
		fakeIDB(t)
		db, err := Open(t.Context(), "idbwait-slow-commit", 1, "kv")
		if err != nil {
			t.Fatal(err)
		}
		defer db.Call("close")
		slowDB := js.Global().Get("Function").New("db", `return new Proxy(db, {
			get(target, key) {
				if (key !== "transaction") return Reflect.get(target, key);
				return (...args) => {
					const tx = target.transaction(...args);
					const origCommit = tx._scheduleCommit.bind(tx);
					tx._scheduleCommit = () => { setTimeout(() => origCommit(), 70); };
					return tx;
				};
			}
		});`).Invoke(db)
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
		defer cancel()
		err = Transaction(ctx, TxOpts{
			DB: slowDB, Store: "kv", Mode: "readwrite", WaitCommit: true,
		}, func(tx *Tx) {
			req := tx.Store.Call("get", "k")
			req.Set("onsuccess", tx.On(func(js.Value, []js.Value) {
				if tx.Claim() {
					tx.Store.Call("put", "saved", "k")
				}
			}))
		})
		if err != nil {
			t.Fatalf("WaitCommit slow commit = %v, want nil", err)
		}
	})

	t.Run("late browser callbacks after timeout never invoke released func", func(t *testing.T) {
		fakeDB := js.Global().Get("Function").New(`return {
			transaction() {
				const req = {};
				const tx = {
					error: null,
					objectStore() { return { get() { return req; }, put() {} }; },
					abort() {
						setTimeout(() => {
							if (req.onsuccess) req.onsuccess({ target: req });
							tx.error = new DOMException("aborted", "AbortError");
							if (tx.onabort) tx.onabort({ target: tx });
						}, 40);
					}
				};
				return tx;
			}
		}`).Invoke()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()
		lateClaim := true
		doneCh := make(chan struct{}, 2)
		doneCount := 0
		err := Transaction(ctx, TxOpts{
			DB: fakeDB, Store: "kv", Mode: "readwrite", WaitCommit: true,
			OnDone: func() { doneCount++; doneCh <- struct{}{} },
		}, func(tx *Tx) {
			req := tx.Store.Call("get", "k")
			req.Set("onsuccess", tx.On(func(js.Value, []js.Value) {
				lateClaim = tx.Claim()
			}))
		})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got %v, want DeadlineExceeded", err)
		}
		select {
		case <-doneCh:
		case <-time.After(time.Second):
			t.Fatal("OnDone did not run after late abort")
		}
		if lateClaim {
			t.Fatal("late request callback saw Claim()==true after timeout")
		}
		if doneCount != 1 {
			t.Fatalf("OnDone count = %d, want 1", doneCount)
		}
	})

	t.Run("stalled tx1 times out and unblocks queued tx2", func(t *testing.T) {
		fakeIDB(t)
		db, err := Open(t.Context(), "idbwait-queue", 1, "kv")
		if err != nil {
			t.Fatal(err)
		}
		defer db.Call("close")
		stalledOnceDB := js.Global().Get("Function").New("db", `
			let first = true;
			return new Proxy(db, {
				get(target, key) {
					if (key !== "transaction") return Reflect.get(target, key);
					return (...args) => {
						const tx = target.transaction(...args);
						if (first) { first = false; tx._step = () => {}; }
						return tx;
					};
				}
			});
		`).Invoke(db)
		err1Ch, err2Ch := make(chan error, 1), make(chan error, 1)
		go func() {
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
			defer cancel()
			err1Ch <- Transaction(ctx, TxOpts{
				DB: stalledOnceDB, Store: "kv", Mode: "readwrite", WaitCommit: false,
			}, func(tx *Tx) {
				tx.Store.Call("put", "v1", "k1")
			})
		}()
		time.Sleep(5 * time.Millisecond)
		go func() {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			err2Ch <- Transaction(ctx, TxOpts{
				DB: stalledOnceDB, Store: "kv", Mode: "readwrite", WaitCommit: true,
			}, func(tx *Tx) {
				if tx.Claim() {
					tx.Store.Call("put", "v2", "k2")
				}
			})
		}()
		if err1 := <-err1Ch; !errors.Is(err1, context.DeadlineExceeded) {
			t.Fatalf("tx1 = %v, want DeadlineExceeded", err1)
		}
		if err2 := <-err2Ch; err2 != nil {
			t.Fatalf("tx2 blocked by timed-out tx1 = %v, want nil", err2)
		}
	})

	t.Run("closed database (versionchange) and VersionError on open", func(t *testing.T) {
		fakeIDB(t)
		db, err := Open(t.Context(), "idbwait-closed", 1, "kv")
		if err != nil {
			t.Fatal(err)
		}
		db.Call("close")
		doneCount := 0
		err = Transaction(t.Context(), TxOpts{
			DB: db, Store: "kv", Mode: "readwrite",
			OnDone: func() { doneCount++ },
		}, func(tx *Tx) {
			tx.Store.Call("put", "x", "k")
		})
		if err == nil || doneCount != 1 {
			t.Fatalf("closed db transaction = (err=%v, doneCount=%d), want (non-nil, 1)", err, doneCount)
		}

		js.Global().Get("__fakeIDB").Call("failNextOpen", "VersionError")
		if _, err := Open(t.Context(), "idbwait-closed", 1, "kv"); !errors.Is(err, ErrOpenFailed) {
			t.Fatalf("VersionError open = %v, want ErrOpenFailed", err)
		}
	})

	t.Run("null open request returns ErrUnavailable", func(t *testing.T) {
		global := js.Global()
		orig := global.Get("indexedDB")
		t.Cleanup(func() { global.Set("indexedDB", orig) })
		global.Set("indexedDB", global.Get("Function").New(`return { open() { return null; } }`).Invoke())
		if _, err := Open(t.Context(), "null-db", 1, "kv"); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("null open request = %v, want ErrUnavailable", err)
		}
	})
}
