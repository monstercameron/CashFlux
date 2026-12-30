// SPDX-License-Identifier: MIT

//go:build js && wasm

package signinstore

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

func TestOpenDatabaseLateSuccessClosesDB(t *testing.T) {
	global := js.Global()
	origIDB := global.Get("indexedDB")
	t.Cleanup(func() { global.Set("indexedDB", origIDB); global.Delete("__lateSignInDB") })
	global.Set("indexedDB", global.Get("Function").New(`
		return {
			open() {
				const req = {};
				const fakeDB = { closed: false, close() { this.closed = true; } };
				globalThis.__lateSignInDB = fakeDB;
				setTimeout(() => {
					req.result = fakeDB;
					if (req.onsuccess) req.onsuccess({ target: req });
				}, 80);
				return req;
			}
		};
	`).Invoke())

	oldLimit := dbWaitLimit
	dbWaitLimit = 30 * time.Millisecond
	t.Cleanup(func() { dbWaitLimit = oldLimit })

	if _, err := openDatabase(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("openDatabase = %v, want DeadlineExceeded", err)
	}
	deadline := time.Now().Add(time.Second)
	for !global.Get("__lateSignInDB").Get("closed").Bool() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !global.Get("__lateSignInDB").Get("closed").Bool() {
		t.Fatal("late openDatabase success did not close database")
	}
}

func TestSwapSlowCommitStillReportsSaved(t *testing.T) {
	fakeIDB(t)
	global := js.Global()
	origIDB := global.Get("indexedDB")
	t.Cleanup(func() { global.Set("indexedDB", origIDB) })

	// Wrap indexedDB.open so the first Swap's readwrite transaction delays commit past dbWaitLimit
	// and rejects abort with InvalidStateError (as real IndexedDB does once committing).
	global.Set("indexedDB", global.Get("Function").New("orig", `
		let wrapped = false;
		return {
			open(name, version) {
				const req = orig.open(name, version);
				if (wrapped) return req;
				wrapped = true;
				const origSet = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(req), "onsuccess");
				let userOnSuccess = null;
				Object.defineProperty(req, "onsuccess", {
					configurable: true,
					set(fn) {
						userOnSuccess = fn;
						const real = req.result;
						if (origSet && origSet.set) origSet.set.call(req, wrapSuccess);
						else req._onsuccess = wrapSuccess;
					},
					get() { return wrapSuccess; }
				});
				function wrapSuccess(ev) {
					const realDB = req.result;
					const proxyDB = new Proxy(realDB, {
						get(target, key) {
							if (key === "transaction") {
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
							const val = Reflect.get(target, key);
							return typeof val === "function" ? val.bind(target) : val;
						}
					});
					Object.defineProperty(req, "result", { value: proxyDB, configurable: true });
					if (userOnSuccess) userOnSuccess(ev);
				}
				return req;
			}
		};
	`).Invoke(origIDB))

	oldLimit := dbWaitLimit
	dbWaitLimit = 30 * time.Millisecond
	t.Cleanup(func() { dbWaitLimit = oldLimit })

	err := (database{}).Swap(nil, "saved-credential")
	dbWaitLimit = oldLimit
	if err != nil {
		t.Fatalf("Swap during slow commit = %v, want nil", err)
	}
	raw, exists, err := (database{}).Read(t.Context())
	if err != nil || !exists || raw != "saved-credential" {
		t.Fatalf("Read after slow commit = (%q, %t, %v), want (saved-credential, true, nil)", raw, exists, err)
	}
}

func TestSwapLateGetAfterTimeoutDoesNotWrite(t *testing.T) {
	fakeIDB(t)
	global := js.Global()
	origIDB := global.Get("indexedDB")
	t.Cleanup(func() { global.Set("indexedDB", origIDB) })

	global.Set("indexedDB", global.Get("Function").New("orig", `
		let wrapped = false;
		return {
			open(name, version) {
				const req = orig.open(name, version);
				if (wrapped) return req;
				wrapped = true;
				let userOnSuccess = null;
				Object.defineProperty(req, "onsuccess", {
					configurable: true,
					set(fn) { userOnSuccess = fn; },
					get() {
						return (ev) => {
							const realDB = req.result;
							const proxyDB = new Proxy(realDB, {
								get(target, key) {
									if (key === "transaction") {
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
									const val = Reflect.get(target, key);
									return typeof val === "function" ? val.bind(target) : val;
								}
							});
							Object.defineProperty(req, "result", { value: proxyDB, configurable: true });
							if (userOnSuccess) userOnSuccess(ev);
						};
					}
				});
				return req;
			}
		};
	`).Invoke(origIDB))

	oldLimit := dbWaitLimit
	dbWaitLimit = 30 * time.Millisecond
	t.Cleanup(func() { dbWaitLimit = oldLimit })

	err := (database{}).Swap(nil, "must-not-be-written")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Swap with stalled get = %v, want DeadlineExceeded", err)
	}
	time.Sleep(120 * time.Millisecond)
	dbWaitLimit = oldLimit
	raw, exists, err := (database{}).Read(t.Context())
	if err != nil || exists || raw != "" {
		t.Fatalf("late get after Swap timeout wrote to store: raw=%q exists=%t err=%v", raw, exists, err)
	}
}

func TestTransactionPanicClosesDatabase(t *testing.T) {
	global := js.Global()
	origIDB := global.Get("indexedDB")
	t.Cleanup(func() { global.Set("indexedDB", origIDB); global.Delete("__panicSignInDB") })
	global.Set("indexedDB", global.Get("Function").New(`
		return {
			open() {
				const req = {};
				const fakeDB = {
					closed: false,
					close() { this.closed = true; },
					transaction() { throw new DOMException("missing store", "NotFoundError"); }
				};
				globalThis.__panicSignInDB = fakeDB;
				setTimeout(() => {
					req.result = fakeDB;
					if (req.onsuccess) req.onsuccess({ target: req });
				}, 0);
				return req;
			}
		};
	`).Invoke())

	if _, _, err := (database{}).Read(t.Context()); err == nil {
		t.Fatal("Read succeeded despite transaction throwing")
	}
	if !global.Get("__panicSignInDB").Get("closed").Bool() {
		t.Fatal("transaction panic leaked database connection open")
	}
}
