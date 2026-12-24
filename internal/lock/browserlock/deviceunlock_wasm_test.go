// SPDX-License-Identifier: MIT

//go:build js && wasm

package browserlock_test

import (
	"bytes"
	"errors"
	"syscall/js"
	"testing"

	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/cryptobox/webbox"
	"github.com/monstercameron/CashFlux/internal/lock"
	"github.com/monstercameron/CashFlux/internal/lock/browserlock"
)

func installFakeWebAuthn(t *testing.T) {
	t.Helper()
	js.Global().Call("eval", `(() => {
		globalThis.__cfPrevPKCDesc = Object.getOwnPropertyDescriptor(globalThis, "PublicKeyCredential");
		globalThis.__cfPrevNavDesc = Object.getOwnPropertyDescriptor(globalThis, "navigator");
		const credBytes = new Uint8Array([1, 2, 3, 4, 5, 6, 7, 8]);
		globalThis.__cfPrfByte = 0x5a;
		Object.defineProperty(globalThis, "PublicKeyCredential", {
			configurable: true,
			value: {
				isUserVerifyingPlatformAuthenticatorAvailable: () => Promise.resolve(true),
				getClientCapabilities: () => Promise.resolve({ prf: true }),
			},
		});
		const nav = globalThis.navigator || {};
		Object.defineProperty(globalThis, "navigator", {
			configurable: true,
			value: Object.assign({}, nav, {
				credentials: {
					create: () => Promise.resolve({ rawId: credBytes.buffer }),
					get: () => {
						const out = new Uint8Array(32);
						out.fill(globalThis.__cfPrfByte);
						return Promise.resolve({
							getClientExtensionResults: () => ({ prf: { results: { first: out.buffer } } }),
						});
					},
				},
			}),
		});
	})()`)
	t.Cleanup(func() {
		js.Global().Call("eval", `(() => {
			if (globalThis.__cfPrevPKCDesc) Object.defineProperty(globalThis, "PublicKeyCredential", globalThis.__cfPrevPKCDesc);
			else delete globalThis.PublicKeyCredential;
			if (globalThis.__cfPrevNavDesc) Object.defineProperty(globalThis, "navigator", globalThis.__cfPrevNavDesc);
			else delete globalThis.navigator;
			delete globalThis.__cfPrevPKCDesc;
			delete globalThis.__cfPrevNavDesc;
			delete globalThis.__cfPrfByte;
		})()`)
	})
}

func TestDeviceUnlockOpensTheStorage(t *testing.T) {
	browserstore.Init()
	ok(t, browserstore.InitError())
	ctx := t.Context()
	vault := browserlock.Vault{Box: &webbox.Box{}}
	dev := browserlock.DeviceUnlock{}

	// Ensure App Lock starts off, then enable it for this test and clean up afterwards.
	if vault.On() {
		t.Fatal("expected App Lock off at start of test")
	}
	t.Cleanup(func() {
		if vault.On() {
			if vault.Locked() {
				_ = vault.Unlock(ctx, "blue kite")
			}
			_ = vault.Set(ctx, "")
		}
	})

	if dev.Available(ctx) {
		t.Fatal("Available should be false without PublicKeyCredential")
	}
	installFakeWebAuthn(t)
	if !dev.Available(ctx) {
		t.Fatal("Available should be true with fake WebAuthn PRF")
	}

	ok(t, vault.Set(ctx, "blue kite"))
	if _, _, reg := dev.Registered(); reg {
		t.Fatal("Registered should be false before Store")
	}

	credID, salt, prf, err := dev.Register(ctx)
	ok(t, err)
	if len(credID) == 0 || len(salt) != 32 || len(prf) != 32 {
		t.Fatalf("Register returned lengths (%d, %d, %d)", len(credID), len(salt), len(prf))
	}
	ok(t, dev.Store(ctx, credID, salt, prf))

	// Lock storage: Registered must still return public credID and salt.
	ok(t, vault.Lock(ctx))
	gotCred, gotSalt, reg := dev.Registered()
	if !reg || !bytes.Equal(gotCred, credID) || !bytes.Equal(gotSalt, salt) {
		t.Fatalf("Registered while locked = (%x, %x, %v)", gotCred, gotSalt, reg)
	}

	// Wrong PRF fails with lock.ErrWrong and keeps storage locked.
	js.Global().Set("__cfPrfByte", 0x99)
	badPRF, err := dev.Authenticate(ctx, gotCred, gotSalt)
	ok(t, err)
	if err := dev.Unlock(ctx, gotCred, badPRF); !errors.Is(err, lock.ErrWrong) {
		t.Fatalf("wrong PRF Unlock: %v, want lock.ErrWrong", err)
	}
	if !vault.Locked() {
		t.Fatal("storage unlocked with wrong PRF")
	}

	// Matching PRF unlocks storage cleanly.
	js.Global().Set("__cfPrfByte", 0x5a)
	goodPRF, err := dev.Authenticate(ctx, gotCred, gotSalt)
	ok(t, err)
	ok(t, dev.Unlock(ctx, gotCred, goodPRF))
	if vault.Locked() {
		t.Fatal("storage still locked after passkey Unlock")
	}

	// Remove clears the passkey wrap.
	ok(t, dev.Remove(ctx))
	if _, _, reg := dev.Registered(); reg {
		t.Fatal("Registered still true after Remove")
	}
}
