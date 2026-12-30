// SPDX-License-Identifier: MIT

//go:build js && wasm

package browserstore

import (
	"context"
	"errors"
	"runtime"
	"syscall/js"
	"testing"
	"time"
)

func bootResult(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(3 * time.Second):
		stack := make([]byte, 1<<20)
		t.Fatalf("BOOT storage stalled\n%s", stack[:runtime.Stack(stack, true)])
		return nil
	}
}

func TestBOOTCompletionCanWaitForQueuedWriteAndBarrier(t *testing.T) {
	initFixture(t)
	done := make(chan error, 1)
	SetSecure("cashflux:boot-first", "first", func(err error) {
		if err != nil {
			done <- err
			return
		}
		nested := make(chan error, 1)
		SetSecure("cashflux:boot-second", "second", func(err error) { nested <- err })
		Barrier()
		done <- <-nested
	})
	RemoveSecure("cashflux:boot-absent", nil)
	if err := bootResult(t, done); err != nil {
		t.Fatal(err)
	}
	value, _, err := GetSecure("cashflux:boot-second")
	if err != nil || value != "second" {
		t.Fatalf("nested write missing: %q %v", value, err)
	}
}

func TestBOOTTransactionTimeoutAbortsAndPreservesRecords(t *testing.T) {
	for _, write := range []bool{false, true} {
		t.Run(map[bool]string{false: "snapshot", true: "write"}[write], func(t *testing.T) {
			initFixture(t)
			put(t, "cashflux:boot-kept", "original")
			original := db
			// Stall a real shim transaction, including transactions queued behind it.
			// The production deadline must abort it and release the database queue.
			db = js.Global().Get("Function").New("db", `return new Proxy(db, {get(target, key) {
    if (key !== "transaction") return Reflect.get(target,key);
    return (...args) => { const tx=target.transaction(...args); tx._step=()=>{}; return tx; };
   }});`).Invoke(original)
			oldLimit := transactionWaitLimit
			transactionWaitLimit = 50 * time.Millisecond
			err := recordTransaction(write, func(tx js.Value, _ func(js.Func), _ func(error)) {
				os := tx.Call("objectStore", idbStoreName)
				if write {
					os.Call("put", "must not commit", "cashflux:boot-kept")
				} else {
					os.Call("get", "cashflux:boot-kept")
				}
			})
			transactionWaitLimit = oldLimit
			db = original
			if !errors.Is(err, context.DeadlineExceeded) || (write && !errors.Is(InitError(), context.DeadlineExceeded)) {
				t.Fatalf("unbounded or unpaused storage: %v / %v", err, InitError())
			}
			// Let the abort callback settle, then check durable bytes using a fresh read.
			secureInitErr = nil
			value, _, readErr := GetSecure("cashflux:boot-kept")
			if readErr != nil || value != "original" {
				t.Fatalf("timeout changed durable source: %q %v", value, readErr)
			}
		})
	}
}

func TestBOOTSnapshotCanceledBeforeRead(t *testing.T) {
	initFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	snapshot, err := ReadSecureSnapshotContext(ctx, []string{"cashflux:dataset"}, nil)
	if !errors.Is(err, context.Canceled) || len(snapshot.Values) != 0 {
		t.Fatalf("canceled read published snapshot: %+v %v", snapshot, err)
	}
}

func TestBOOTCanceledQueuedRepairNeverWrites(t *testing.T) {
	initFixture(t)
	put(t, "cashflux:dataset", "original")
	snapshot, err := ReadSecureSnapshot([]string{"cashflux:dataset"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	blocked := make(chan struct{})
	started := make(chan struct{})
	enqueue(func() { close(started); <-blocked })
	<-started
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	SetSecureSnapshotBatchContext(ctx, map[string]string{"cashflux:dataset": "late repair"}, snapshot, []string{"cashflux:dataset"}, func(err error) { done <- err })
	cancel()
	close(blocked)
	if err := bootResult(t, done); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled repair = %v", err)
	}
	value, _, err := GetSecure("cashflux:dataset")
	if err != nil || value != "original" {
		t.Fatalf("late repair changed source: %q %v", value, err)
	}
}

func TestBOOTOpenDeadlineDoesNotSeedReplacement(t *testing.T) {
	fixture(t)
	oldLimit := openWaitLimit
	openWaitLimit = 50 * time.Millisecond
	defer func() { openWaitLimit = oldLimit }()
	js.Global().Set("indexedDB", js.Global().Get("Function").New("return {open:()=>({})}").Invoke())
	Init()
	if InitError() == nil || Durable() || SecureKeyState() != nil || len(cache) != 0 {
		t.Fatal("stalled database open was mistaken for an empty usable profile")
	}
}

func TestBOOTOpenThrowDoesNotCrash(t *testing.T) {
	fixture(t)
	js.Global().Set("indexedDB", js.Global().Get("Function").New(`return {open(){ throw new DOMException("The operation is insecure.", "SecurityError"); }}`).Invoke())
	Init()
	if InitError() == nil || Durable() || SecureKeyState() != nil {
		t.Fatalf("thrown SecurityError: InitError=%v Durable=%t", InitError(), Durable())
	}
}

func TestBOOTKeyServiceDeadlineDoesNotSeedReplacement(t *testing.T) {
	fixture(t)
	oldLimit := secureInitWaitLimit
	secureInitWaitLimit = 50 * time.Millisecond
	defer func() { secureInitWaitLimit = oldLimit }()
	factory := js.Global().Get("indexedDB")
	js.Global().Set("indexedDB", js.Global().Get("Function").New("factory", `return {open(name,...args) {
  if(name.startsWith("cashflux-atrest-keys-v1:")) return {};
  return factory.open(name,...args);
 }};`).Invoke(factory))
	Init()
	if InitError() == nil || SecureKeyState() != nil || len(cache) != 0 {
		t.Fatal("stalled key open was mistaken for an empty usable profile")
	}
}

func TestBOOTLateCompletionAfterDeadline(t *testing.T) {
	initFixture(t)
	original := db
	db = js.Global().Get("Function").New("db", `return new Proxy(db,{get(target,key){
  if(key!=="transaction") return Reflect.get(target,key);
  return (...args)=>{
   const tx=target.transaction(...args);
   globalThis.__bootLateTransaction=tx;
   Object.defineProperty(tx,"oncomplete",{set(cb){this._lateComplete=cb},get(){return null}});
   return tx;
  };
 }});`).Invoke(original)
	oldLimit := transactionWaitLimit
	transactionWaitLimit = 50 * time.Millisecond
	err := recordTransaction(false, func(tx js.Value, _ func(js.Func), _ func(error)) {
		tx.Call("objectStore", idbStoreName).Call("get", "cashflux:dataset")
	})
	transactionWaitLimit = oldLimit
	db = original
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("missing complete = %v", err)
	}
	tx := js.Global().Get("__bootLateTransaction")
	tx.Get("_lateComplete").Invoke()
	js.Global().Delete("__bootLateTransaction")
	// A late terminal event must reach a live callback, rather than a released
	// js.Func; a following ordinary read must still complete.
	if _, _, err := GetSecure("cashflux:dataset"); err != nil {
		t.Fatal(err)
	}
}

func TestBOOTOpenLateSuccessAfterDeadlineClosesDBAndStaysPaused(t *testing.T) {
	fixture(t)
	oldLimit := openWaitLimit
	openWaitLimit = 30 * time.Millisecond
	defer func() { openWaitLimit = oldLimit }()
	js.Global().Set("indexedDB", js.Global().Get("Function").New(`
		return {
			open() {
				const req = {};
				const fakeDB = {
					closed: false,
					close() { this.closed = true; },
					objectStoreNames: { contains(n) { return n === "kv"; } }
				};
				globalThis.__lateBootDB = fakeDB;
				setTimeout(() => {
					req.result = fakeDB;
					if (req.onsuccess) req.onsuccess({ target: req });
				}, 80);
				return req;
			}
		};
	`).Invoke())
	defer js.Global().Delete("__lateBootDB")

	Init()
	if InitError() == nil || Durable() {
		t.Fatalf("after open deadline: InitError=%v Durable=%t", InitError(), Durable())
	}
	time.Sleep(130 * time.Millisecond)
	if !js.Global().Get("__lateBootDB").Get("closed").Bool() {
		t.Fatal("late IndexedDB open after Init deadline did not close database")
	}
	if Durable() || db.Truthy() {
		t.Fatalf("late IndexedDB open mutated storage state: Durable=%t dbTruthy=%t", Durable(), db.Truthy())
	}
}

func TestBOOTKeyServiceLateSettleAfterDeadlineDoesNotMutateOrMigrate(t *testing.T) {
	fixture(t)
	oldLimit := secureInitWaitLimit
	secureInitWaitLimit = 30 * time.Millisecond
	defer func() { secureInitWaitLimit = oldLimit }()
	factory := js.Global().Get("indexedDB")
	js.Global().Set("indexedDB", js.Global().Get("Function").New("factory", `
		return {
			open(name, ...args) {
				if (!name.startsWith("cashflux-atrest-keys-v1:")) {
					return factory.open(name, ...args);
				}
				const req = { result: null, error: null, onupgradeneeded: null, onsuccess: null, onerror: null };
				setTimeout(() => {
					const inner = factory.open(name, ...args);
					inner.onupgradeneeded = (ev) => {
						req.result = inner.result;
						if (req.onupgradeneeded) req.onupgradeneeded({ target: req });
					};
					inner.onsuccess = (ev) => {
						req.result = inner.result;
						if (req.onsuccess) req.onsuccess({ target: req });
					};
					inner.onerror = (ev) => {
						req.error = inner.error;
						if (req.onerror) req.onerror({ target: req });
					};
				}, 90);
				return req;
			}
		};
	`).Invoke(factory))

	Init()
	if InitError() == nil || SecureKeyState() != nil {
		t.Fatalf("after key deadline: InitError=%v keyState=%v", InitError(), SecureKeyState())
	}
	deadline := time.Now().Add(800 * time.Millisecond)
	for time.Now().Before(deadline) {
		if SecureKeyState() != nil || len(cache) != 0 {
			t.Fatalf("late key-service open published keys or cache after Init timed out: keyState=%v cache=%d", SecureKeyState(), len(cache))
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func TestBOOTWriteLateGetAfterDeadlineDoesNotPut(t *testing.T) {
	initFixture(t)
	put(t, "cashflux:boot-late-write", "original")
	expected, present, err := (idbRecords{}).Read("cashflux:boot-late-write")
	if err != nil || !present {
		t.Fatalf("Read initial = (%q, %t, %v)", expected, present, err)
	}
	original := db
	db = js.Global().Get("Function").New("db", `return new Proxy(db, {
		get(target, key) {
			if (key !== "transaction") return Reflect.get(target, key);
			return (...args) => {
				const tx = target.transaction(...args);
				const origStep = tx._step.bind(tx);
				let delayed = false;
				tx._step = () => {
					if (!delayed) {
						delayed = true;
						setTimeout(() => origStep(), 80);
						return;
					}
					origStep();
				};
				tx.abort = () => {};
				return tx;
			};
		}
	});`).Invoke(original)
	oldLimit := transactionWaitLimit
	transactionWaitLimit = 30 * time.Millisecond
	err = (idbRecords{}).Replace("cashflux:boot-late-write", "late-overwrite", &expected)
	transactionWaitLimit = oldLimit
	db = original
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Replace with stalled get = %v, want DeadlineExceeded", err)
	}
	time.Sleep(120 * time.Millisecond)
	secureInitErr = nil
	after, present, err := (idbRecords{}).Read("cashflux:boot-late-write")
	if err != nil || !present || after != expected {
		t.Fatalf("late get after Replace timeout wrote to IndexedDB: got=%q want=%q err=%v", after, expected, err)
	}
}

func TestBOOTMigrationLateCompletionAfterDeadlineDoesNotPublishCache(t *testing.T) {
	// Seed one plaintext record in the kv store, then run Init with a delayed migration write
	// that finishes after secureInitWaitLimit expires.
	fixture(t)
	factory := js.Global().Get("indexedDB")
	// Pre-populate a plaintext key in cashflux-kv before Init runs.
	preReq := factory.Call("open", idbName, 1)
	preDone := make(chan struct{})
	var onUp, onOk js.Func
	onUp = js.FuncOf(func(js.Value, []js.Value) any {
		d := preReq.Get("result")
		if !d.Get("objectStoreNames").Call("contains", idbStoreName).Bool() {
			d.Call("createObjectStore", idbStoreName)
		}
		return nil
	})
	onOk = js.FuncOf(func(js.Value, []js.Value) any {
		d := preReq.Get("result")
		tx := d.Call("transaction", idbStoreName, "readwrite")
		tx.Call("objectStore", idbStoreName).Call("put", `{"accounts":[]}`, "cashflux:dataset")
		var onComp js.Func
		onComp = js.FuncOf(func(js.Value, []js.Value) any {
			d.Call("close")
			onComp.Release()
			close(preDone)
			return nil
		})
		tx.Set("oncomplete", onComp)
		return nil
	})
	preReq.Set("onupgradeneeded", onUp)
	preReq.Set("onsuccess", onOk)
	<-preDone
	onUp.Release()
	onOk.Release()

	// Wrap cashflux-kv so the first readwrite transaction (during active.Migrate) stalls 110ms.
	js.Global().Set("indexedDB", js.Global().Get("Function").New("factory", `
		let delayedWrite = false;
		return {
			open(name, ...args) {
				const req = factory.open(name, ...args);
				if (name.startsWith("cashflux-atrest-keys-v1:")) return req;
				const origSet = (target) => {
					const origTx = target.transaction.bind(target);
					target.transaction = (storeName, mode, ...rest) => {
						const tx = origTx(storeName, mode, ...rest);
						if (mode === "readwrite" && !delayedWrite) {
							delayedWrite = true;
							globalThis.__migrationWriteStarted = true;
							const origStep = tx._step.bind(tx);
							let first = true;
							tx._step = () => {
								if (first) {
									first = false;
									setTimeout(() => origStep(), 600);
									return;
								}
								origStep();
							};
						}
						return tx;
					};
				};
				const wrapper = { result: null, error: null, onupgradeneeded: null, onsuccess: null, onerror: null };
				req.onupgradeneeded = (ev) => {
					wrapper.result = req.result;
					if (wrapper.onupgradeneeded) wrapper.onupgradeneeded({ target: wrapper });
				};
				req.onsuccess = (ev) => {
					origSet(req.result);
					wrapper.result = req.result;
					if (wrapper.onsuccess) wrapper.onsuccess({ target: wrapper });
				};
				req.onerror = (ev) => {
					wrapper.error = req.error;
					if (wrapper.onerror) wrapper.onerror({ target: wrapper });
				};
				return wrapper;
			}
		};
	`).Invoke(factory))

	oldLimit := secureInitWaitLimit
	secureInitWaitLimit = 350 * time.Millisecond
	defer func() {
		secureInitWaitLimit = oldLimit
		js.Global().Delete("__migrationWriteStarted")
	}()

	Init()
	if InitError() == nil {
		t.Fatalf("Init with stalled migration did not time out")
	}
	if !js.Global().Get("__migrationWriteStarted").Bool() {
		t.Fatalf("test did not reach migration write before timeout")
	}
	// Wait past the 600ms delayed migration write and confirm late migration did not populate cache.
	deadline := time.Now().Add(900 * time.Millisecond)
	for time.Now().Before(deadline) {
		mu.Lock()
		gotLen := len(cache)
		mu.Unlock()
		if gotLen != 0 {
			t.Fatalf("abandoned migration published %d cache entries after Init timed out", gotLen)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestBOOTLateAbortThrowingInvalidStateDoesNotCrash(t *testing.T) {
	initFixture(t)
	put(t, "cashflux:boot-abort-throw", "original")
	expected, present, err := (idbRecords{}).Read("cashflux:boot-abort-throw")
	if err != nil || !present {
		t.Fatalf("Read initial = (%q, %t, %v)", expected, present, err)
	}
	original := db
	db = js.Global().Get("Function").New("db", `return new Proxy(db, {
		get(target, key) {
			if (key !== "transaction") return Reflect.get(target, key);
			return (...args) => {
				const tx = target.transaction(...args);
				const origStep = tx._step.bind(tx);
				let delayed = false;
				tx._step = () => {
					if (!delayed) {
						delayed = true;
						setTimeout(() => origStep(), 80);
						return;
					}
					origStep();
				};
				tx.abort = () => {
					throw new DOMException("Transaction is already finished", "InvalidStateError");
				};
				return tx;
			};
		}
	});`).Invoke(original)
	oldLimit := transactionWaitLimit
	transactionWaitLimit = 30 * time.Millisecond
	err = (idbRecords{}).Replace("cashflux:boot-abort-throw", "late-overwrite", &expected)
	transactionWaitLimit = oldLimit
	db = original
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Replace with throwing abort = %v, want DeadlineExceeded", err)
	}
	// Let the delayed onsuccess run after timeout: calling abortTx on the finished transaction
	// must not panic the Wasm runtime.
	time.Sleep(120 * time.Millisecond)
	secureInitErr = nil
	after, present, err := (idbRecords{}).Read("cashflux:boot-abort-throw")
	if err != nil || !present || after != expected {
		t.Fatalf("after throwing abort: got=%q want=%q err=%v", after, expected, err)
	}
}
