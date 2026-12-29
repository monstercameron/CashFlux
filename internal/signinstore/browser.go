// SPDX-License-Identifier: MIT

//go:build js && wasm

package signinstore

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/keyring"
)

var dbWaitLimit = 10 * time.Second

const (
	databaseName = "cashflux-sign-in"
	objectStore  = "sign-in"
	rowKey       = "current"
	channelName  = "cashflux-sign-in"
	// lockName is that of the present app, so that a tab with it and one with this take turns too.
	lockName = "cashflux-token-refresh"
)

// All of this waits for events of the browser: call it from a goroutine, never from a callback.

// NewKeeper returns the Keeper of this browser. It opens nothing before it is used.
func NewKeeper() Keeper { return Keeper{Row: database{}, Keys: browserKeys, Clock: time.Now} }

func browserKeys(name string, used bool) (atrest.RecordCipher, func(), error) {
	scope := keyring.LocalScope("")
	store, err := atrest.NewBrowserKeyStore(scope, name)
	if err != nil {
		return nil, nil, err
	}
	keys, err := atrest.OpenKeyService(store, scope, name, used)
	if errors.Is(err, atrest.ErrKeyStateChanged) { // another tab has made it at the same time
		keys, err = atrest.OpenKeyService(store, scope, name, used)
	}
	if err != nil {
		store.Close()
		return nil, nil, err
	}
	return keys, func() { keys.Lock(); store.Close() }, nil
}

// database is the Row. It is open only while it is used, so that it is never in the way of deleting it.
type database struct{}

func caught(err *error) {
	if r := recover(); r != nil {
		*err = fmt.Errorf("signinstore: %v", r)
	}
}

func failure(what string, err js.Value) error {
	if err.Type() == js.TypeObject {
		return fmt.Errorf("signinstore: %s: %s", what, err.Get("name").String())
	}
	return fmt.Errorf("signinstore: %s", what)
}

// handlers are callbacks that live as long as what they wait for.
type handlers []js.Func

func (h *handlers) on(target js.Value, event string, do func()) {
	f := js.FuncOf(func(js.Value, []js.Value) any { do(); return nil })
	*h = append(*h, f)
	target.Set(event, f)
}

func (h *handlers) release() {
	for _, f := range *h {
		f.Release()
	}
}

func openDatabase(ctx context.Context) (db js.Value, err error) {
	defer caught(&err)
	ctx, cancel := context.WithTimeout(ctx, dbWaitLimit)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return db, err
	}
	factory := js.Global().Get("indexedDB")
	if !factory.Truthy() {
		return db, errors.New("signinstore: this browser has no database")
	}
	request := factory.Call("open", databaseName, 1)
	done := make(chan error, 1)
	var once sync.Once
	settle := func(e error) { once.Do(func() { done <- e }) }
	var on handlers
	on.on(request, "onupgradeneeded", func() {
		var err error
		func() { defer caught(&err); request.Get("result").Call("createObjectStore", objectStore) }()
		if err != nil {
			request.Get("transaction").Call("abort")
		}
	})
	on.on(request, "onsuccess", func() { settle(nil) })
	on.on(request, "onerror", func() { settle(failure("open", request.Get("error"))) })
	select {
	case err := <-done:
		on.release()
		if err != nil {
			return db, err
		}
		return request.Get("result"), nil
	case <-ctx.Done():
		go func() {
			if <-done == nil {
				func() { defer func() { _ = recover() }(); request.Get("result").Call("close") }()
			}
			on.release()
		}()
		return db, fmt.Errorf("signinstore: open timed out: %w", ctx.Err())
	}
}

const (
	txWaiting int32 = iota
	txActive
	txTimedOut
)

// transaction runs use on what is stored now, and returns when all of it is on the disk or none.
// A readwrite transaction that has already entered use waits for the browser's final complete or
// abort so Swap never reports not saved when the commit still lands.
func transaction(ctx context.Context, mode string, use func(store, now js.Value) error) (err error) {
	defer caught(&err)
	ctx, cancel := context.WithTimeout(ctx, dbWaitLimit)
	defer cancel()
	db, err := openDatabase(ctx)
	if err != nil {
		return err
	}
	var on handlers
	handedOff := false
	defer func() {
		if !handedOff {
			on.release()
			func() { defer func() { _ = recover() }(); db.Call("close") }()
		}
	}()
	tx := db.Call("transaction", objectStore, mode, map[string]any{"durability": "strict"})
	done := make(chan error, 1)
	var once sync.Once
	settle := func(e error) { once.Do(func() { done <- e }) }
	var state atomic.Int32
	var refused error
	on.on(tx, "oncomplete", func() { settle(nil) })
	on.on(tx, "onabort", func() {
		if refused == nil {
			refused = failure("the browser did not save", tx.Get("error"))
		}
		settle(refused)
	})
	store := tx.Call("objectStore", objectStore)
	request := store.Call("get", rowKey)
	on.on(request, "onsuccess", func() {
		if !state.CompareAndSwap(txWaiting, txActive) {
			func() { defer func() { _ = recover() }(); tx.Call("abort") }()
			return
		}
		func() { defer caught(&refused); refused = use(store, request.Get("result")) }()
		if refused != nil {
			tx.Call("abort")
		}
	})
	select {
	case err = <-done:
		return err
	case <-ctx.Done():
		if mode == "readwrite" && !state.CompareAndSwap(txWaiting, txTimedOut) {
			return <-done
		}
		state.Store(txTimedOut)
		handedOff = true
		func() { defer func() { _ = recover() }(); tx.Call("abort") }()
		go func() {
			<-done
			on.release()
			func() { defer func() { _ = recover() }(); db.Call("close") }()
		}()
		return fmt.Errorf("signinstore: transaction timed out: %w", ctx.Err())
	}
}

func (database) Read(ctx context.Context) (raw string, exists bool, err error) {
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	err = transaction(ctx, "readonly", func(_, now js.Value) error {
		if exists = !now.IsUndefined(); exists && now.Type() == js.TypeString {
			raw = now.String()
		}
		return nil
	})
	if err != nil {
		return "", false, err
	}
	return raw, exists, nil
}

func (database) Swap(old *string, next string) error {
	return transaction(context.Background(), "readwrite", func(store, now js.Value) error {
		empty := now.IsUndefined()
		if empty != (old == nil) || !empty && now.Type() == js.TypeString && now.String() != *old || !empty && now.Type() != js.TypeString && *old != "" {
			return connection.ErrMoved
		}
		store.Call("put", next, rowKey)
		return nil
	})
}

// Turn is the connection.Turn of the tabs of this browser. Without locks each tab has its own.
type Turn struct{}

var _ connection.Turn = Turn{}

// localTurn serializes token renewal within this tab when navigator.locks is unavailable.
var localTurn = make(chan struct{}, 1)

// Take waits until no other tab has the turn. The browser gives it back when this tab closes.
func (Turn) Take(ctx context.Context) (release func(), err error) {
	defer caught(&err)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	navigator := js.Global().Get("navigator")
	if !navigator.Truthy() || !navigator.Get("locks").Truthy() {
		select {
		case localTurn <- struct{}{}:
			return func() { <-localTurn }, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	options := js.Global().Get("Object").New()
	stop := js.Global().Get("AbortController").New()
	options.Set("signal", stop.Get("signal"))
	got, over := make(chan js.Value, 1), make(chan error, 1)
	var on handlers
	var hold js.Func
	granted := js.FuncOf(func(js.Value, []js.Value) any {
		hold = js.FuncOf(func(_ js.Value, args []js.Value) any { got <- args[0]; return nil })
		return js.Global().Get("Promise").New(hold)
	})
	ended := js.FuncOf(func(js.Value, []js.Value) any { over <- nil; return nil })
	failed := js.FuncOf(func(_ js.Value, args []js.Value) any { over <- failure("wait for the other tabs", args[0]); return nil })
	on = append(on, granted, ended, failed)
	navigator.Get("locks").Call("request", lockName, options, granted).Call("then", ended, failed)
	finish := func() { <-over; on.release(); hold.Release() }

	select {
	case done := <-got:
		return func() { done.Invoke(); finish() }, nil
	case err := <-over:
		on.release()
		return nil, err
	case <-ctx.Done():
		stop.Call("abort")
		go func() { // the turn can have come at the same moment
			select {
			case done := <-got:
				done.Invoke()
				finish()
			case <-over:
				on.release()
			}
		}()
		return nil, ctx.Err()
	}
}

// Tabs tells the other tabs that the sign-in changed, and never what it is now. heard runs when another
// one says so. In a browser that cannot do that, a tab finds out at its next renewal.
func Tabs(heard func()) (tell, stop func()) {
	nothing := func() {}
	class := js.Global().Get("BroadcastChannel")
	if !class.Truthy() {
		return nothing, nothing
	}
	channel := class.New(channelName)
	var on handlers
	on.on(channel, "onmessage", func() { go heard() })
	return func() { channel.Call("postMessage", "changed") }, func() { channel.Set("onmessage", js.Null()); channel.Call("close"); on.release() }
}
