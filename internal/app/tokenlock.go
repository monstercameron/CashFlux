// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/connection"
)

// tokenRefreshLockName is shared by every tab in this origin. Taking one lock
// also serializes cookie refreshes, whose credential JavaScript cannot read.
const tokenRefreshLockName = "cashflux-token-refresh"

// tokenRefreshLockStorageKey is the shared localStorage lease key used when
// navigator.locks is unavailable.
const tokenRefreshLockStorageKey = "cashflux:token-refresh-lock"

var (
	tokenRefreshLocalMu     sync.Mutex
	tokenLockOwnerSeq       atomic.Uint64
	tokenLockLeaseTTL       = 15 * time.Second
	tokenLockRenewInterval  = 5 * time.Second
	tokenLockClaimWait      = 25 * time.Millisecond
	tokenLockPollInterval   = 40 * time.Millisecond
	tokenLockAcquireTimeout = 30 * time.Second
)

func browserNow() time.Time {
	return time.UnixMilli(int64(js.Global().Get("Date").Call("now").Float()))
}

// withTokenRefreshLock starts fn only INSIDE the granted lock callback. That
// callback returns a Promise immediately so the JS event loop can deliver RPC
// and IndexedDB events while Go works. The Promise stays pending until fn has
// finished, including its durable credential write; a timeout must never let a
// second tab in while that commit is outstanding. Network calls have their own
// context deadlines, and the browser releases the lock if a tab crashes.
//
// When navigator.locks is unavailable, a shared localStorage lease with owner
// verification, periodic renewal, and expiry takeover coordinates across tabs.
// A rejected or timed-out lock request does not run fn unlocked: callers observe
// that their work did not run and fail closed.
// BLOCKING: call from a Go goroutine, never from a synchronous JS callback.
func withTokenRefreshLock(fn func()) {
	navigator := js.Global().Get("navigator")
	if !navigator.Truthy() || !navigator.Get("locks").Truthy() {
		withFallbackRefreshLock(fn)
		return
	}
	locks := navigator.Get("locks")
	finished := make(chan struct{})
	var executor js.Func
	executed := false
	failed := false
	callback := js.FuncOf(func(js.Value, []js.Value) any {
		executed = true
		executor = js.FuncOf(func(_ js.Value, args []js.Value) any {
			resolve := args[0]
			go func() {
				fn()
				resolve.Invoke()
			}()
			return nil
		})
		return js.Global().Get("Promise").New(executor)
	})
	settled := js.FuncOf(func(js.Value, []js.Value) any { close(finished); return nil })
	rejected := js.FuncOf(func(js.Value, []js.Value) any {
		failed = true
		close(finished)
		return nil
	})
	locks.Call("request", tokenRefreshLockName, callback).Call("then", settled, rejected)
	<-finished
	callback.Release()
	settled.Release()
	rejected.Release()
	if executed {
		executor.Release()
	}
	if failed {
		slog.Error("could not acquire the session refresh lock")
	}
}

func withFallbackRefreshLock(fn func()) {
	tokenRefreshLocalMu.Lock()
	defer tokenRefreshLocalMu.Unlock()
	if !hasFallbackLockStorage() {
		fn()
		return
	}
	if !withStorageRefreshLock(newTokenLockOwner(), fn) {
		slog.Error("could not acquire the fallback session refresh lock")
	}
}

func newTokenLockOwner() string {
	var buf [8]byte
	_, _ = rand.Read(buf[:])
	return fmt.Sprintf("tab-%d-%s", tokenLockOwnerSeq.Add(1), hex.EncodeToString(buf[:]))
}

func hasFallbackLockStorage() (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	ls := js.Global().Get("localStorage")
	return ls.Truthy() && ls.Get("getItem").Type() == js.TypeFunction &&
		ls.Get("setItem").Type() == js.TypeFunction && ls.Get("removeItem").Type() == js.TypeFunction
}

func readTokenLockLease() (lease connection.Lease, present bool, ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	val := js.Global().Get("localStorage").Call("getItem", tokenRefreshLockStorageKey)
	if val.IsNull() || val.IsUndefined() || val.Type() != js.TypeString {
		return connection.Lease{}, false, true
	}
	lease, present = connection.ParseLease(val.String())
	return lease, present, true
}

func writeTokenLockLease(lease connection.Lease) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	raw, err := lease.Encode()
	if err != nil {
		return false
	}
	js.Global().Get("localStorage").Call("setItem", tokenRefreshLockStorageKey, raw)
	return true
}

func releaseTokenLockLease(owner string) {
	defer func() { _ = recover() }()
	lease, present, ok := readTokenLockLease()
	if ok && present && lease.HeldBy(owner) {
		js.Global().Get("localStorage").Call("removeItem", tokenRefreshLockStorageKey)
	}
}

// withStorageRefreshLock coordinates across tabs using a localStorage lease with
// claim verification, periodic renewal, and expiry takeover. Returns false if the
// lock could not be acquired before tokenLockAcquireTimeout (fail closed).
func withStorageRefreshLock(owner string, fn func()) bool {
	deadline := browserNow().Add(tokenLockAcquireTimeout)
	for {
		now := browserNow()
		lease, present, ok := readTokenLockLease()
		if !ok {
			return false
		}
		if !present || lease.Available(owner, now) {
			if !writeTokenLockLease(connection.NewLease(owner, now, tokenLockLeaseTTL)) {
				return false
			}
			time.Sleep(tokenLockClaimWait)
			check, stillThere, ok := readTokenLockLease()
			if !ok {
				return false
			}
			if stillThere && check.HeldBy(owner) {
				break
			}
		}
		if browserNow().After(deadline) {
			return false
		}
		time.Sleep(tokenLockPollInterval)
	}

	stopRenew := make(chan struct{})
	renewDone := make(chan struct{})
	go func() {
		defer close(renewDone)
		ticker := time.NewTicker(tokenLockRenewInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stopRenew:
				return
			case <-ticker.C:
				lease, present, ok := readTokenLockLease()
				if ok && present && lease.HeldBy(owner) {
					_ = writeTokenLockLease(connection.NewLease(owner, browserNow(), tokenLockLeaseTTL))
				}
			}
		}
	}()

	defer func() {
		close(stopRenew)
		<-renewDone
		releaseTokenLockLease(owner)
	}()
	fn()
	return true
}
