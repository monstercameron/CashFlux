// SPDX-License-Identifier: MIT

//go:build js && wasm

package artifactstore

import (
	"context"
	"errors"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

func TestOpenIDBStalledDoesNotHang(t *testing.T) {
	global := js.Global()
	origIDB := global.Get("indexedDB")
	t.Cleanup(func() { global.Set("indexedDB", origIDB) })
	global.Set("indexedDB", global.Get("Function").New("return {open:()=>({})}").Invoke())

	oldLimit := openIDBWaitLimit
	openIDBWaitLimit = 50 * time.Millisecond
	t.Cleanup(func() { openIDBWaitLimit = oldLimit })

	done := make(chan error, 1)
	go func() {
		_, err := OpenIDB()
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got %v, want context.DeadlineExceeded", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("OpenIDB hung forever when indexedDB.open never settled")
	}
}

func TestOpenBrowserDiskDoesNotHangWhenGateLockIsHeld(t *testing.T) {
	ensureFakeIDB(t)
	global := js.Global()
	obj := global.Get("Object")
	origNav := obj.Call("getOwnPropertyDescriptor", global, "navigator")
	t.Cleanup(func() {
		if origNav.Truthy() {
			obj.Call("defineProperty", global, "navigator", origNav)
		} else {
			global.Delete("navigator")
		}
	})
	locks := global.Get("Function").New(`return {
		request(name, opts, cb) {
			return new Promise((resolve, reject) => {
				if (opts && opts.signal) {
					opts.signal.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")));
				}
			});
		}
	}`).Invoke()
	nav := obj.New()
	nav.Set("locks", locks)
	obj.Call("defineProperty", global, "navigator", map[string]any{"configurable": true, "writable": true, "value": nav})

	oldLimit := attendWaitLimit
	attendWaitLimit = 50 * time.Millisecond
	t.Cleanup(func() { attendWaitLimit = oldLimit })

	done := make(chan struct {
		disk *BrowserDisk
		err  error
	}, 1)
	go func() {
		d, err := OpenBrowserDisk()
		done <- struct {
			disk *BrowserDisk
			err  error
		}{d, err}
	}()
	select {
	case got := <-done:
		if got.err != nil || got.disk == nil {
			t.Fatalf("got (%v, %v), want open disk with attended=false", got.disk, got.err)
		}
		if got.disk.attended {
			t.Fatal("disk reported attended=true even though gateLock was held")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("OpenBrowserDisk hung forever when gateLock was held by another window")
	}
}

func TestBrowserDiskTransactionStalledDoesNotHang(t *testing.T) {
	ensureFakeIDB(t)
	installStorageEstimate(t, 0, 1<<20, true)
	disk, err := OpenBrowserDisk()
	if err != nil {
		t.Fatal(err)
	}
	origDB := disk.db
	disk.db = js.Global().Get("Function").New("db", `return new Proxy(db, {
		get(target, key) {
			if (key !== "transaction") return Reflect.get(target, key);
			return (...args) => { const tx = target.transaction(...args); tx._step = () => {}; return tx; };
		}
	});`).Invoke(origDB)

	oldLimit := transactionWaitLimit
	transactionWaitLimit = 50 * time.Millisecond
	t.Cleanup(func() { transactionWaitLimit = oldLimit })

	done := make(chan error, 1)
	go func() {
		_, err := disk.Read("missing")
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got %v, want context.DeadlineExceeded", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("BrowserDisk.Read hung forever on a stalled IndexedDB transaction")
	}
}

func TestOpenBrowserDiskNotAttendedWhenOpenLockTimesOut(t *testing.T) {
	ensureFakeIDB(t)
	global := js.Global()
	obj := global.Get("Object")
	origNav := obj.Call("getOwnPropertyDescriptor", global, "navigator")
	t.Cleanup(func() {
		if origNav.Truthy() {
			obj.Call("defineProperty", global, "navigator", origNav)
		} else {
			global.Delete("navigator")
		}
	})
	// Another window already holds openLock (query reports 1 holder). gateLock is granted at once,
	// while openLock ignores abort and grants late after attendWaitLimit.
	locks := global.Get("Function").New(`
		const state = { openHeld: 1, openReleased: false, grantOpenLate: null };
		globalThis.__testLocks = state;
		return {
			request(name, opts, cb) {
				if (name === "cashflux:files:gate") {
					return Promise.resolve().then(() => cb({ name }));
				}
				if (name === "cashflux:files:open") {
					return new Promise((resolve) => {
						state.grantOpenLate = () => {
							state.openHeld++;
							Promise.resolve(cb({ name })).finally(() => {
								state.openHeld--;
								state.openReleased = true;
								resolve();
							});
						};
					});
				}
				return Promise.resolve(cb({ name }));
			},
			query() {
				const held = [];
				for (let i = 0; i < state.openHeld; i++) held.push({ name: "cashflux:files:open" });
				return Promise.resolve({ held });
			}
		};
	`).Invoke()
	t.Cleanup(func() { global.Delete("__testLocks") })
	nav := obj.New()
	nav.Set("locks", locks)
	obj.Call("defineProperty", global, "navigator", map[string]any{"configurable": true, "writable": true, "value": nav})

	oldLimit := attendWaitLimit
	attendWaitLimit = 40 * time.Millisecond
	t.Cleanup(func() { attendWaitLimit = oldLimit })

	disk, err := OpenBrowserDisk()
	if err != nil {
		t.Fatal(err)
	}
	if disk.attended {
		t.Fatal("disk reported attended=true even though openLock timed out")
	}
	ran := false
	if err := disk.Alone(func() error { ran = true; return nil }); !errors.Is(err, kernel.ErrOpenElsewhere) || ran {
		t.Fatalf("Alone on uncounted window: err=%v ran=%t, want ErrOpenElsewhere and ran=false", err, ran)
	}
	// If the browser grants openLock late after attend gave up, it must release immediately instead of staying held.
	state := global.Get("__testLocks")
	state.Call("grantOpenLate")
	deadline := time.Now().Add(time.Second)
	for !state.Get("openReleased").Bool() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !state.Get("openReleased").Bool() || state.Get("openHeld").Int() != 1 {
		t.Fatalf("late openLock grant stayed held: released=%v held=%d", state.Get("openReleased").Bool(), state.Get("openHeld").Int())
	}
}

func TestOpenBrowserDiskLateGateGrantDoesNotAcquireOpenLock(t *testing.T) {
	ensureFakeIDB(t)
	global := js.Global()
	obj := global.Get("Object")
	origNav := obj.Call("getOwnPropertyDescriptor", global, "navigator")
	t.Cleanup(func() {
		if origNav.Truthy() {
			obj.Call("defineProperty", global, "navigator", origNav)
		} else {
			global.Delete("navigator")
		}
	})
	locks := global.Get("Function").New(`
		const state = { openRequested: false, gateReleased: false, grantGateLate: null };
		globalThis.__testGate = state;
		return {
			request(name, opts, cb) {
				if (name === "cashflux:files:gate") {
					return new Promise((resolve) => {
						state.grantGateLate = () => {
							Promise.resolve(cb({ name })).finally(() => {
								state.gateReleased = true;
								resolve();
							});
						};
					});
				}
				state.openRequested = true;
				return Promise.resolve(cb({ name }));
			}
		};
	`).Invoke()
	t.Cleanup(func() { global.Delete("__testGate") })
	nav := obj.New()
	nav.Set("locks", locks)
	obj.Call("defineProperty", global, "navigator", map[string]any{"configurable": true, "writable": true, "value": nav})

	oldLimit := attendWaitLimit
	attendWaitLimit = 40 * time.Millisecond
	t.Cleanup(func() { attendWaitLimit = oldLimit })

	disk, err := OpenBrowserDisk()
	if err != nil {
		t.Fatal(err)
	}
	if disk.attended {
		t.Fatal("disk reported attended=true after gateLock timed out")
	}
	state := global.Get("__testGate")
	state.Call("grantGateLate")
	deadline := time.Now().Add(time.Second)
	for !state.Get("gateReleased").Bool() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !state.Get("gateReleased").Bool() {
		t.Fatal("late gateLock grant never released")
	}
	if state.Get("openRequested").Bool() {
		t.Fatal("late gateLock grant requested openLock after attend already timed out")
	}
}

func TestBrowserDiskSwapSlowCommitStillReportsSaved(t *testing.T) {
	ensureFakeIDB(t)
	installStorageEstimate(t, 0, 1<<20, true)
	disk, err := OpenBrowserDisk()
	if err != nil {
		t.Fatal(err)
	}
	defer disk.Close()
	origDB := disk.db
	disk.db = js.Global().Get("Function").New("db", `return new Proxy(db, {
		get(target, key) {
			if (key !== "transaction") return Reflect.get(target, key);
			return (...args) => {
				const tx = target.transaction(...args);
				const origCommit = tx._scheduleCommit.bind(tx);
				tx._scheduleCommit = () => {
					tx._committing = true;
					setTimeout(() => origCommit(), 80);
				};
				const origAbort = tx.abort.bind(tx);
				tx.abort = () => {
					if (tx._committing) throw new DOMException("already committing", "InvalidStateError");
					return origAbort();
				};
				return tx;
			};
		}
	});`).Invoke(origDB)

	oldLimit := transactionWaitLimit
	transactionWaitLimit = 30 * time.Millisecond
	t.Cleanup(func() { transactionWaitLimit = oldLimit })

	want := &Object{MIME: "application/pdf", Data: []byte("%PDF"), Size: 4, Written: 1000}
	swapped, err := disk.Swap("doc-slow", nil, want)
	transactionWaitLimit = oldLimit
	disk.db = origDB
	if err != nil || !swapped {
		t.Fatalf("Swap during slow commit = (%t, %v), want (true, nil)", swapped, err)
	}
	got, err := disk.Read("doc-slow")
	if err != nil || got == nil || string(got.Data) != "%PDF" {
		t.Fatalf("Read after slow commit = (%+v, %v)", got, err)
	}
}

func TestBrowserDiskSwapLateGetAfterTimeoutDoesNotWrite(t *testing.T) {
	ensureFakeIDB(t)
	installStorageEstimate(t, 0, 1<<20, true)
	disk, err := OpenBrowserDisk()
	if err != nil {
		t.Fatal(err)
	}
	defer disk.Close()
	origDB := disk.db
	disk.db = js.Global().Get("Function").New("db", `return new Proxy(db, {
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
				// Simulate an abort that arrives after the late get callback begins.
				tx.abort = () => {};
				return tx;
			};
		}
	});`).Invoke(origDB)

	oldLimit := transactionWaitLimit
	transactionWaitLimit = 30 * time.Millisecond
	t.Cleanup(func() { transactionWaitLimit = oldLimit })

	swapped, err := disk.Swap("doc-late-get", nil, &Object{MIME: "application/pdf", Data: []byte("%PDF"), Size: 4, Written: 1000})
	if !errors.Is(err, context.DeadlineExceeded) || swapped {
		t.Fatalf("Swap with stalled get = (%t, %v), want (false, DeadlineExceeded)", swapped, err)
	}
	// Let the delayed get callback fire.
	time.Sleep(120 * time.Millisecond)
	transactionWaitLimit = oldLimit
	disk.db = origDB
	got, err := disk.Read("doc-late-get")
	if err != nil || got != nil {
		t.Fatalf("late get after Swap timeout wrote to store: got=%+v err=%v", got, err)
	}
}

func TestOpenIDBLateSuccessClosesDatabase(t *testing.T) {
	global := js.Global()
	origIDB := global.Get("indexedDB")
	t.Cleanup(func() { global.Set("indexedDB", origIDB); global.Delete("__lateOpenDB") })
	global.Set("indexedDB", global.Get("Function").New(`
		return {
			open() {
				const req = {};
				const fakeDB = { closed: false, close() { this.closed = true; } };
				globalThis.__lateOpenDB = fakeDB;
				setTimeout(() => {
					req.result = fakeDB;
					if (req.onsuccess) req.onsuccess({ target: req });
				}, 80);
				return req;
			}
		};
	`).Invoke())

	oldLimit := openIDBWaitLimit
	openIDBWaitLimit = 30 * time.Millisecond
	t.Cleanup(func() { openIDBWaitLimit = oldLimit })

	if _, err := OpenIDB(); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("OpenIDB = %v, want DeadlineExceeded", err)
	}
	deadline := time.Now().Add(time.Second)
	for !global.Get("__lateOpenDB").Get("closed").Bool() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !global.Get("__lateOpenDB").Get("closed").Bool() {
		t.Fatal("late OpenIDB success did not close database")
	}
}

func TestBrowserDiskAwaitBoundsStalledStoragePromises(t *testing.T) {
	global := js.Global()
	obj := global.Get("Object")
	origNav := obj.Call("getOwnPropertyDescriptor", global, "navigator")
	t.Cleanup(func() {
		if origNav.Truthy() {
			obj.Call("defineProperty", global, "navigator", origNav)
		} else {
			global.Delete("navigator")
		}
	})
	nav := global.Get("Function").New(`
		return {
			storage: {
				estimate() {
					return new Promise((resolve) => { globalThis.__lateEstimateResolve = resolve; });
				},
				persisted() { return new Promise(() => {}); },
				persist() { return new Promise(() => {}); }
			}
		};
	`).Invoke()
	obj.Call("defineProperty", global, "navigator", map[string]any{"configurable": true, "writable": true, "value": nav})
	t.Cleanup(func() { global.Delete("__lateEstimateResolve") })

	oldLimit := promiseWaitLimit
	promiseWaitLimit = 40 * time.Millisecond
	t.Cleanup(func() { promiseWaitLimit = oldLimit })

	var disk BrowserDisk
	done := make(chan error, 1)
	go func() {
		_, _, err := disk.Room()
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Room() with stalled promise = %v, want DeadlineExceeded", err)
		}
	case <-time.After(400 * time.Millisecond):
		t.Fatal("Room() hung when navigator.storage.estimate() never settled")
	}
	// Late resolution after timeout must not panic on a released js.Func.
	if res := global.Get("__lateEstimateResolve"); res.Truthy() {
		res.Invoke(map[string]any{"usage": 100, "quota": 1000})
	}
}

func TestBrowserDiskSwapRecoversSynchronousPutThrow(t *testing.T) {
	ensureFakeIDB(t)
	installStorageEstimate(t, 0, 1<<20, true)
	disk, err := OpenBrowserDisk()
	if err != nil {
		t.Fatal(err)
	}
	disk.db = js.Global().Get("Function").New("db", `return new Proxy(db, {
		get(target, key) {
			if (key !== "transaction") return Reflect.get(target, key);
			return (...args) => {
				const tx = target.transaction(...args);
				const origStore = tx.objectStore.bind(tx);
				tx.objectStore = (name) => {
					const st = origStore(name);
					st.put = () => { throw new DOMException("The quota has been exceeded.", "QuotaExceededError"); };
					return st;
				};
				return tx;
			};
		}
	});`).Invoke(disk.db)

	oldLimit := transactionWaitLimit
	transactionWaitLimit = 200 * time.Millisecond
	t.Cleanup(func() { transactionWaitLimit = oldLimit })

	ok, err := disk.Swap("doc-full", nil, &Object{MIME: "application/pdf", Data: []byte("%PDF-1.7"), Size: 8, Written: 1})
	if ok || !errors.Is(err, ErrFull) {
		t.Fatalf("Swap when put throws QuotaExceededError: got (ok=%v, err=%v), want (false, ErrFull)", ok, err)
	}
}
