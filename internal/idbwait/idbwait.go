// SPDX-License-Identifier: MIT

//go:build js && wasm

// Package idbwait bounds IndexedDB database opens and transactions with a context deadline,
// ensuring late browser callbacks never invoke released js.Func values, late opens close their
// database, and readwrite commits never race with timeout aborts.
package idbwait

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"syscall/js"
)

var (
	// ErrUnavailable reports that indexedDB is absent in the global scope or a database handle is empty.
	ErrUnavailable = errors.New("idbwait: indexedDB unavailable")
	// ErrOpenFailed reports that an indexedDB.open request settled with onerror.
	ErrOpenFailed = errors.New("idbwait: open failed")
	// ErrOpenThrown reports that indexedDB.open threw a synchronous JavaScript exception.
	ErrOpenThrown = errors.New("idbwait: open threw")
)

const (
	txWaiting int32 = iota
	txActive
	txTimedOut
)

// ValueReason formats a JavaScript error or exception value, preferring DOMException.name.
func ValueReason(cause js.Value) string {
	if !cause.Truthy() {
		return "the browser gives no reason"
	}
	if cause.Type() == js.TypeObject {
		if name := cause.Get("name"); name.Type() == js.TypeString && name.String() != "" {
			return name.String()
		}
	}
	return cause.Call("toString").String()
}

// PanicReason formats a recovered panic value, preferring DOMException.name when available.
func PanicReason(recovered any) string {
	switch v := recovered.(type) {
	case js.Error:
		return ValueReason(v.Value)
	case js.Value:
		return ValueReason(v)
	default:
		return fmt.Sprint(recovered)
	}
}

// Open opens an IndexedDB database and creates store during onupgradeneeded if absent.
// If ctx expires first, Open returns ctx.Err() and closes the database if onsuccess arrives later.
func Open(ctx context.Context, name string, version int, store string) (db js.Value, err error) {
	if err := ctx.Err(); err != nil {
		return js.Value{}, err
	}
	idb := js.Global().Get("indexedDB")
	if !idb.Truthy() {
		return js.Value{}, ErrUnavailable
	}
	req, err := callOpen(idb, name, version)
	if err != nil {
		return js.Value{}, err
	}
	if !req.Truthy() {
		return js.Value{}, ErrUnavailable
	}
	type result struct {
		db  js.Value
		err error
	}
	ch := make(chan result, 1)
	var once sync.Once
	settle := func(r result) { once.Do(func() { ch <- r }) }
	var onUpgrade, onSuccess, onError js.Func
	release := func() { onUpgrade.Release(); onSuccess.Release(); onError.Release() }
	onUpgrade = js.FuncOf(func(js.Value, []js.Value) any {
		if store != "" {
			var upErr any
			func() {
				defer func() { upErr = recover() }()
				if u := req.Get("result"); !u.Get("objectStoreNames").Call("contains", store).Bool() {
					u.Call("createObjectStore", store)
				}
			}()
			if upErr != nil {
				func() { defer func() { _ = recover() }(); req.Get("transaction").Call("abort") }()
			}
		}
		return nil
	})
	onSuccess = js.FuncOf(func(js.Value, []js.Value) any { settle(result{db: req.Get("result")}); return nil })
	onError = js.FuncOf(func(_ js.Value, args []js.Value) any {
		settle(result{err: fmt.Errorf("%w: %s", ErrOpenFailed, ValueReason(eventError(req, args)))})
		return nil
	})
	req.Set("onupgradeneeded", onUpgrade)
	req.Set("onsuccess", onSuccess)
	req.Set("onerror", onError)
	select {
	case r := <-ch:
		release()
		return r.db, r.err
	case <-ctx.Done():
		go func() {
			if r := <-ch; r.err == nil && r.db.Truthy() {
				func() { defer func() { _ = recover() }(); r.db.Call("close") }()
			}
			release()
		}()
		return js.Value{}, fmt.Errorf("idbwait: open %s timed out: %w", name, ctx.Err())
	}
}

func callOpen(idb js.Value, name string, version int) (req js.Value, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			req, err = js.Value{}, fmt.Errorf("%w: %s", ErrOpenThrown, PanicReason(recovered))
		}
	}()
	return idb.Call("open", name, version), nil
}

func eventError(owner js.Value, args []js.Value) js.Value {
	if owner.Truthy() {
		if e := owner.Get("error"); e.Truthy() {
			return e
		}
	}
	if len(args) > 0 && args[0].Truthy() {
		if target := args[0].Get("target"); target.Truthy() {
			return target.Get("error")
		}
	}
	return js.Undefined()
}

// TxOpts configures a bounded IndexedDB transaction.
type TxOpts struct {
	DB               js.Value
	Store, Mode      string
	Durability       string // optional, e.g. "strict"
	WaitCommit       bool   // keep waiting after ctx expires once a readwrite Tx calls Claim()
	FailOnErrorEvent bool   // record tx.onerror as a transaction failure even before onabort
	OnTimeout        func(error)
	OnDone           func()
	MapError         func(cause js.Value, recovered any, event string) error
}

// Tx exposes an active bounded IndexedDB transaction to work callbacks.
type Tx struct {
	Raw, Store js.Value
	mode       string
	waitCommit bool
	state      *atomic.Int32
	Retain     func(js.Func)
	Fail       func(error)
	settle     func(error)
	mapErr     func(js.Value, any, string) error
}

// On wraps fn with panic recovery (aborting and failing the transaction on throw) and retains it.
func (t *Tx) On(fn func(js.Value, []js.Value)) js.Func {
	cb := js.FuncOf(func(this js.Value, args []js.Value) any {
		defer func() {
			if recovered := recover(); recovered != nil {
				t.Abort()
				err := t.mapErr(js.Undefined(), recovered, "panic")
				t.Fail(err)
				t.settle(err)
			}
		}()
		fn(this, args)
		return nil
	})
	t.Retain(cb)
	return cb
}

// Claim transitions a WaitCommit readwrite transaction past waiting so timeout waits for commit,
// and reports whether the transaction has not timed out.
func (t *Tx) Claim() bool {
	if t.waitCommit && t.mode == "readwrite" {
		return t.state.CompareAndSwap(txWaiting, txActive)
	}
	return t.state.Load() != txTimedOut
}

// Abort requests an abort on the underlying transaction, ignoring JS exceptions.
func (t *Tx) Abort() {
	if t.Raw.Truthy() {
		defer func() { _ = recover() }()
		t.Raw.Call("abort")
	}
}

// Transaction opens an IndexedDB transaction, invokes work, and waits for completion or ctx.Done.
func Transaction(ctx context.Context, opts TxOpts, work func(tx *Tx)) (err error) {
	finishDone := func() {
		if opts.OnDone != nil {
			opts.OnDone()
		}
	}
	if err := ctx.Err(); err != nil {
		finishDone()
		return err
	}
	if !opts.DB.Truthy() {
		finishDone()
		return ErrUnavailable
	}
	mapErr := opts.MapError
	if mapErr == nil {
		mapErr = defaultTxError
	}
	var callbacks []js.Func
	var handedOff bool
	var releaseOnce sync.Once
	releaseAll := func() {
		releaseOnce.Do(func() {
			for _, fn := range callbacks {
				fn.Release()
			}
			finishDone()
		})
	}
	var raw js.Value
	var state atomic.Int32
	done, txDone := make(chan error, 1), make(chan struct{})
	defer func() {
		if recovered := recover(); recovered != nil {
			err = mapErr(js.Undefined(), recovered, "panic")
			state.Store(txTimedOut)
			if raw.Truthy() {
				func() { defer func() { _ = recover() }(); raw.Call("abort") }()
			}
			if len(callbacks) > 0 {
				select {
				case <-txDone:
				default:
					handedOff = true
					go func() { <-txDone; releaseAll() }()
				}
			}
		}
		if !handedOff {
			releaseAll()
		}
	}()
	raw = openTx(opts)
	store := raw.Call("objectStore", opts.Store)
	retain := func(fn js.Func) { callbacks = append(callbacks, fn) }
	fail, settle := bindTxEvents(raw, opts, mapErr, retain, done, txDone)
	tx := &Tx{Raw: raw, Store: store, mode: opts.Mode, waitCommit: opts.WaitCommit,
		state: &state, Retain: retain, Fail: fail, settle: settle, mapErr: mapErr}
	work(tx)
	err, handedOff = waitTx(ctx, opts, tx, &state, done, txDone, releaseAll)
	return err
}

func bindTxEvents(raw js.Value, opts TxOpts, mapErr func(js.Value, any, string) error, retain func(js.Func), done chan<- error, txDone chan struct{}) (fail, settle func(error)) {
	var once, doneOnce sync.Once
	settle = func(e error) { once.Do(func() { done <- e }) }
	finishTx := func() { doneOnce.Do(func() { close(txDone) }) }
	var failure error
	var reqErr js.Value
	fail = func(e error) {
		if failure == nil && e != nil {
			failure = e
		}
	}
	bind := func(event string, fn func(js.Value, []js.Value) any) {
		f := js.FuncOf(fn)
		retain(f)
		raw.Set(event, f)
	}
	bind("oncomplete", func(js.Value, []js.Value) any { finishTx(); settle(failure); return nil })
	bind("onerror", func(_ js.Value, args []js.Value) any {
		if e := eventError(js.Undefined(), args); e.Truthy() {
			reqErr = e
		}
		if opts.FailOnErrorEvent && failure == nil {
			failure = mapErr(txCause(raw, reqErr), nil, "error")
		}
		return nil
	})
	bind("onabort", func(js.Value, []js.Value) any {
		finishTx()
		if failure != nil {
			settle(failure)
			return nil
		}
		settle(mapErr(txCause(raw, reqErr), nil, "abort"))
		return nil
	})
	return fail, settle
}

func openTx(opts TxOpts) js.Value {
	if opts.Durability != "" {
		jsOpts := js.Global().Get("Object").New()
		jsOpts.Set("durability", opts.Durability)
		return opts.DB.Call("transaction", opts.Store, opts.Mode, jsOpts)
	}
	return opts.DB.Call("transaction", opts.Store, opts.Mode)
}

func txCause(raw, reqErr js.Value) js.Value {
	if e := raw.Get("error"); e.Truthy() {
		return e
	}
	return reqErr
}

func waitTx(ctx context.Context, opts TxOpts, tx *Tx, state *atomic.Int32, done <-chan error, txDone <-chan struct{}, releaseAll func()) (error, bool) {
	deferIfPending := func() bool {
		select {
		case <-txDone:
			return false
		default:
			go func() { <-txDone; releaseAll() }()
			return true
		}
	}
	select {
	case err := <-done:
		return err, deferIfPending()
	case <-ctx.Done():
		if opts.WaitCommit && opts.Mode == "readwrite" && !state.CompareAndSwap(txWaiting, txTimedOut) {
			return <-done, deferIfPending()
		}
		state.Store(txTimedOut)
		err := fmt.Errorf("idbwait: transaction timed out: %w", ctx.Err())
		tx.Abort()
		if opts.OnTimeout != nil {
			opts.OnTimeout(err)
		}
		go func() { <-txDone; releaseAll() }()
		return err, true
	}
}

func defaultTxError(cause js.Value, recovered any, event string) error {
	if recovered != nil {
		return fmt.Errorf("idbwait: transaction %s: %s", event, PanicReason(recovered))
	}
	return fmt.Errorf("idbwait: transaction %s: %s", event, ValueReason(cause))
}
