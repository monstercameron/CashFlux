// SPDX-License-Identifier: MIT

//go:build js && wasm

package artifactstore

import (
	"context"
	"errors"
	"syscall/js"
	"testing"
	"time"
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
