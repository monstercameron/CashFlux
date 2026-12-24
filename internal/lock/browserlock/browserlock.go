// SPDX-License-Identifier: MIT

//go:build js && wasm

// Package browserlock is what internal/lock needs of the browser: the key of the encrypted storage, the
// wrong tries, the clipboard, and whether somebody is there.
package browserlock

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/cryptobox/webbox"
	"github.com/monstercameron/CashFlux/internal/keyring"
	"github.com/monstercameron/CashFlux/internal/lock"
	"github.com/monstercameron/CashFlux/internal/saved"
)

// Vault is the key of the storage of internal/browserstore. Call browserstore.Init before it is used.
type Vault struct {
	// Box is forgotten when CashFlux is locked, because it holds keys that were made from the passcode.
	Box *webbox.Box
}

var _ lock.Vault = Vault{}

// On implements lock.Vault.
func (Vault) On() bool { state := browserstore.SecureKeyState(); return state != nil && state.AppLock }

// Plain implements lock.Vault.
func (Vault) Plain() bool {
	state := browserstore.SecureKeyState()
	return state != nil && !state.AppLock && !browserstore.Locked()
}

// Locked implements lock.Vault.
func (Vault) Locked() bool { return browserstore.AsksPasscode() }

// wait runs one of the functions that report to a callback.
func wait(start func(done func(error))) error {
	done := make(chan error, 1)
	start(func(err error) { done <- err })
	return <-done
}

// Unlock implements lock.Vault.
func (Vault) Unlock(_ context.Context, passcode string) error {
	err := browserstore.UnlockSecure(passcode)
	if errors.Is(err, atrest.ErrKeyStateChanged) {
		if err := browserstore.ReopenSecure(); err != nil || !browserstore.AsksPasscode() {
			return err
		}
		err = browserstore.UnlockSecure(passcode)
	}
	if errors.Is(err, keyring.ErrUnwrapFailed) || errors.Is(err, keyring.ErrAuthenticationFailed) {
		return errors.Join(lock.ErrWrong, err)
	}
	return err
}

// Reopen implements lock.Vault.
func (v Vault) Reopen(context.Context) error {
	v.Box.Forget()
	return browserstore.ReopenSecure()
}

// Lock implements lock.Vault. What was being written is written before.
func (v Vault) Lock(context.Context) error {
	v.Box.Forget()
	return wait(func(done func(error)) { browserstore.LockSecureThen(func() { done(nil) }) })
}

// Set implements keep.Key.
func (v Vault) Set(_ context.Context, passcode string) error {
	v.Box.Forget()
	switch on := v.On(); {
	case passcode != "" && on:
		return wait(func(done func(error)) { browserstore.ChangePasscodeSecure(passcode, done) })
	case passcode != "":
		return wait(func(done func(error)) { browserstore.EnableAppLockSecure(passcode, done) })
	case on:
		return wait(browserstore.DisableAppLockSecure)
	}
	return nil
}

// triesName is not one of the names that the encrypted storage takes over, because the lock screen needs
// it while that is closed.
const triesName = "cf.applockTries"

// Tries keeps the wrong tries for all windows, readable without the passcode. Somebody who can change
// what the browser stores can also change them.
type Tries struct{}

var _ lock.Tries = Tries{}

// Tries implements lock.Tries.
func (Tries) Tries() (raw string) {
	defer func() { _ = recover() }() // a browser can forbid it
	if value := js.Global().Get("localStorage").Call("getItem", triesName); value.Type() == js.TypeString {
		return value.String()
	}
	return ""
}

// KeepTries implements lock.Tries.
func (Tries) KeepTries(raw string) (err error) {
	defer func() {
		if refused := recover(); refused != nil {
			err = errors.New("browserlock: the browser keeps nothing")
		}
	}()
	if raw == "" {
		js.Global().Get("localStorage").Call("removeItem", triesName)
		return nil
	}
	js.Global().Get("localStorage").Call("setItem", triesName, raw)
	return nil
}

// Salt returns 16 random bytes in hexadecimal.
func Salt() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

// kept is how long a password stays in the clipboard.
const kept = 30 * time.Second

// Copy puts text into the clipboard and empties the clipboard later. A browser that does not let CashFlux
// look at the clipboard empties it as well, because a password that stays is worse than something lost.
func Copy(_ context.Context, text string) error {
	clipboard := js.Global().Get("navigator").Get("clipboard")
	if !clipboard.Truthy() {
		return errors.New("browserlock: no clipboard here")
	}
	if _, err := await(clipboard.Call("writeText", text)); err != nil {
		return err
	}
	time.AfterFunc(kept, func() {
		if clipboard.Get("readText").Type() == js.TypeFunction {
			if now, err := await(clipboard.Call("readText")); err == nil && now.String() != text {
				return
			}
		}
		_, _ = await(clipboard.Call("writeText", ""))
	})
	return nil
}

func await(promise js.Value) (js.Value, error) {
	values, errs := make(chan js.Value, 1), make(chan error, 1)
	answer := func(f func(js.Value)) js.Func {
		return js.FuncOf(func(_ js.Value, args []js.Value) any {
			if len(args) == 0 {
				args = []js.Value{js.Undefined()}
			}
			f(args[0])
			return nil
		})
	}
	done := answer(func(value js.Value) { values <- value })
	failed := answer(func(value js.Value) { errs <- errors.New(js.Global().Get("String").Invoke(value).String()) })
	defer done.Release()
	defer failed.Release()
	promise.Call("then", done, failed)
	select {
	case value := <-values:
		return value, nil
	case err := <-errs:
		return js.Undefined(), err
	}
}

// look is how often the app looks whether somebody is still there.
const look = 15 * time.Second

// lockChannelName carries a bare "lock" notice between windows of the app so that locking one window
// locks every other open window as well. No passcode or household data ever travels on it.
const lockChannelName = "cashflux:lock"

var (
	channelMu   sync.Mutex
	lockChannel js.Value
)

func openLockChannel() js.Value {
	channelMu.Lock()
	defer channelMu.Unlock()
	if lockChannel.Truthy() {
		return lockChannel
	}
	ctor := js.Global().Get("BroadcastChannel")
	if !ctor.Truthy() {
		return js.Undefined()
	}
	defer func() { _ = recover() }()
	lockChannel = ctor.New(lockChannelName)
	return lockChannel
}

// NotifyLocked tells other open windows of the app that this window locked. Best-effort: a browser
// without BroadcastChannel leaves other windows to lock on their own timer.
func NotifyLocked() {
	ch := openLockChannel()
	if !ch.Truthy() {
		return
	}
	defer func() { _ = recover() }()
	ch.Call("postMessage", "lock")
}

// Attach tells l when somebody does something, and lets it look at the time and at other windows. It is
// for as long as the page is there.
func Attach(ctx context.Context, l *lock.Lock) {
	see := func() { go func() { _ = l.Look(ctx) }() }
	if ch := openLockChannel(); ch.Truthy() {
		ch.Set("onmessage", js.FuncOf(func(_ js.Value, args []js.Value) any {
			if len(args) > 0 && args[0].Get("data").Type() == js.TypeString && args[0].Get("data").String() == "lock" {
				go func() { _ = l.LockElsewhere(ctx) }()
			}
			return nil
		}))
	}
	document := js.Global().Get("document")
	listen := func(event string, do func()) {
		document.Call("addEventListener", event, js.FuncOf(func(js.Value, []js.Value) any { do(); return nil }), map[string]any{"passive": true, "capture": true})
	}
	for _, event := range []string{"pointerdown", "pointermove", "keydown", "wheel", "touchstart"} {
		listen(event, func() {
			if !l.Seen() {
				go func() { _ = l.Back(ctx) }()
			}
		})
	}
	// While the window is hidden the browser may stop the clock below.
	listen("visibilitychange", see)
	for _, name := range []string{saved.GenerationKey, saved.LockKey} {
		browserstore.Watch(name, func(string, bool) { see() })
	}
	go func() {
		for range time.Tick(look) {
			if ctx.Err() != nil {
				return
			}
			_ = l.Look(ctx)
		}
	}()
}
