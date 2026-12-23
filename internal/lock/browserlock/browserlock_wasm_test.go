// SPDX-License-Identifier: MIT

//go:build js && wasm

package browserlock_test

import (
	"errors"
	"os"
	"syscall/js"
	"testing"

	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/cryptobox/webbox"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/keep/browserdisk"
	"github.com/monstercameron/CashFlux/internal/lock"
	"github.com/monstercameron/CashFlux/internal/lock/browserlock"
	"github.com/monstercameron/CashFlux/internal/saved"
)

// TestMain gives the tests a storage where there is no browser, as under Node.
func TestMain(m *testing.M) {
	if !js.Global().Get("indexedDB").Truthy() {
		script, err := os.ReadFile("../../localdb/testdata/fake_indexeddb.js")
		if err != nil {
			panic(err)
		}
		js.Global().Call("eval", string(script))
		js.Global().Call("eval", `globalThis.BroadcastChannel = undefined;
			if (!globalThis.crypto?.subtle) globalThis.crypto = require("node:crypto").webcrypto;
			const kept = new Map();
			Object.defineProperty(globalThis, "localStorage", { configurable: true, value: {
				get length() { return kept.size; }, key: (i) => [...kept.keys()][i] ?? null, getItem: (k) => kept.get(k) ?? null,
				setItem: (k, v) => { kept.set(k, String(v)); }, removeItem: (k) => { kept.delete(k); },
			} });`)
	}
	os.Exit(m.Run())
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// One test, because a page has one storage.
func TestThePasscodeOpensTheStorage(t *testing.T) {
	if (browserlock.Vault{}).Plain() {
		t.Error("a storage that is not open yet needs no passcode for certain")
	}
	browserstore.Init()
	ok(t, browserstore.InitError())
	ctx, vault, disk := t.Context(), browserlock.Vault{Box: &webbox.Box{}}, browserdisk.Disk{}
	reads := func(want string) {
		t.Helper()
		now, err := disk.Read(ctx, []string{saved.SignInsKey}, nil)
		if err != nil || now.Errors[saved.SignInsKey] != nil || now.Values[saved.SignInsKey] != want {
			t.Fatalf("read %q, %v, %v, want %q", now.Values[saved.SignInsKey], now.Errors, err, want)
		}
	}
	if vault.On() || vault.Locked() || !vault.Plain() {
		t.Fatal("a new storage is locked")
	}
	ok(t, disk.Write(ctx, map[string]string{saved.SignInsKey: "one"}, nil))

	ok(t, vault.Set(ctx, "blue kite"))
	ok(t, vault.Set(ctx, "blue kite")) // as after a crash
	ok(t, vault.Set(ctx, "green boat"))
	if !vault.On() || vault.Locked() || vault.Plain() {
		t.Fatalf("on %v, locked %v", vault.On(), vault.Locked())
	}
	reads("one")
	ok(t, vault.Lock(ctx))
	if !vault.Locked() || vault.Plain() {
		t.Fatal("it is open")
	}
	if _, err := disk.Read(ctx, []string{saved.SignInsKey}, nil); !errors.Is(err, keep.ErrLocked) {
		t.Errorf("reading while it is locked: %v", err)
	}
	if err := disk.Write(ctx, map[string]string{saved.SignInsKey: "two"}, nil); !errors.Is(err, keep.ErrLocked) {
		t.Errorf("writing while it is locked: %v", err)
	}
	for _, wrong := range []string{"blue kite", "Green boat", "green boat "} {
		if err := vault.Unlock(ctx, wrong); !errors.Is(err, lock.ErrWrong) {
			t.Errorf("%q: %v", wrong, err)
		}
	}
	ok(t, vault.Unlock(ctx, "green boat"))
	reads("one")

	// As in a window that finds out that another one has changed the key.
	ok(t, vault.Reopen(ctx))
	if !vault.Locked() || !vault.On() {
		t.Error("it does not ask for the passcode again")
	}
	ok(t, vault.Unlock(ctx, "green boat"))
	ok(t, vault.Set(ctx, ""))
	ok(t, vault.Set(ctx, ""))
	ok(t, vault.Reopen(ctx))
	if vault.On() || vault.Locked() {
		t.Error("it is still locked")
	}
	reads("one")
}

func TestTriesAreReadableWithoutThePasscode(t *testing.T) {
	var tries browserlock.Tries
	if got := tries.Tries(); got != "" {
		t.Fatalf("there is %q", got)
	}
	ok(t, tries.KeepTries(`{"wrong":1}`))
	if got := tries.Tries(); got != `{"wrong":1}` {
		t.Errorf("it kept %q", got)
	}
	ok(t, tries.KeepTries(""))
	if got := tries.Tries(); got != "" {
		t.Errorf("there is still %q", got)
	}
}

func TestSalts(t *testing.T) {
	one, err := browserlock.Salt()
	ok(t, err)
	two, err := browserlock.Salt()
	ok(t, err)
	if len(one) != 32 || one == two {
		t.Errorf("%q and %q", one, two)
	}
}

func TestNotifyLockedBroadcastsToOtherWindows(t *testing.T) {
	old := js.Global().Get("BroadcastChannel")
	defer js.Global().Set("BroadcastChannel", old)
	js.Global().Call("eval", `globalThis.__lockSent = [];
		globalThis.BroadcastChannel = class {
			constructor(name) { this.name = name; }
			postMessage(msg) { globalThis.__lockSent.push({ name: this.name, msg }); }
		};`)
	browserlock.NotifyLocked()
	sent := js.Global().Get("__lockSent")
	if sent.Length() != 1 || sent.Index(0).Get("name").String() != "cashflux:lock" || sent.Index(0).Get("msg").String() != "lock" {
		t.Fatalf("broadcast sent = %d entries", sent.Length())
	}
}
