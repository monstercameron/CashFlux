// SPDX-License-Identifier: MIT

//go:build js && wasm

package artifactstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

var (
	attendWaitLimit      = 5 * time.Second
	promiseWaitLimit     = 10 * time.Second
	transactionWaitLimit = 30 * time.Second
)

// The Web Locks that windows of the app share. Every window holds openLock for as long as it is open,
// and holds gateLock while it gets it. Whoever wants to be alone closes the gate and counts the windows.
const (
	openLock = "cashflux:files:open"
	gateLock = "cashflux:files:gate"
)

// BrowserDisk is the Disk of the browser: the IndexedDB of earlier versions, with more fields in
// each object that they do not look at. Its methods wait for the browser, so they must not be called
// from an event callback.
type BrowserDisk struct {
	db js.Value
	// attended says that this window is counted among those that are open.
	attended bool
}

// OpenBrowserDisk opens the store of files and says that this window is open. While another window
// deletes files, it waits.
func OpenBrowserDisk() (*BrowserDisk, error) {
	store, err := OpenIDB()
	if err != nil {
		return nil, err
	}
	disk := &BrowserDisk{db: store.db}
	disk.attended = attend() == nil
	return disk, nil
}

// await waits for a promise up to promiseWaitLimit. On timeout, callbacks stay alive until the
// browser settles so a late resolution never calls a released Go function.
func await(promise js.Value) (js.Value, error) {
	type answer struct {
		value js.Value
		err   error
	}
	ch := make(chan answer, 1)
	var once sync.Once
	settle := func(a answer) { once.Do(func() { ch <- a }) }
	done := js.FuncOf(func(_ js.Value, args []js.Value) any {
		value := js.Undefined()
		if len(args) > 0 {
			value = args[0]
		}
		settle(answer{value: value})
		return nil
	})
	failed := js.FuncOf(func(_ js.Value, args []js.Value) any {
		settle(answer{err: errors.New(reason(args...))})
		return nil
	})
	release := func() {
		done.Release()
		failed.Release()
	}
	promise.Call("then", done, failed)
	timer := time.NewTimer(promiseWaitLimit)
	defer timer.Stop()
	select {
	case got := <-ch:
		release()
		return got.value, got.err
	case <-timer.C:
		go func() { <-ch; release() }()
		return js.Undefined(), fmt.Errorf("artifactstore: browser request timed out: %w", context.DeadlineExceeded)
	}
}

func reason(args ...js.Value) string {
	if len(args) == 0 || !args[0].Truthy() {
		return "the browser gives no reason"
	}
	return args[0].Call("toString").String()
}

// Close closes the open database connection. Subsequent operations fail until a
// new BrowserDisk is opened.
func (d *BrowserDisk) Close() {
	if d == nil || !d.db.Truthy() {
		return
	}
	defer func() { _ = recover() }()
	d.db.Call("close")
}

func isQuotaError(cause js.Value) bool {
	if !cause.Truthy() {
		return false
	}
	if cause.Type() == js.TypeObject {
		if name := cause.Get("name"); name.Type() == js.TypeString && name.String() == "QuotaExceededError" {
			return true
		}
	}
	return strings.Contains(reason(cause), "QuotaExceededError")
}

const (
	txWaiting int32 = iota
	txCommitting
	txTimedOut
)

// transaction runs work on the store in one transaction and waits until that is complete.
// claim transitions a readwrite transaction past its wait window before it issues a write,
// so a slow commit is never reported as failed while the browser still saves it, and a late
// callback after a wait timeout never writes.
func (d *BrowserDisk) transaction(mode string, work func(store js.Value, retain func(js.Func), claim func() bool)) (err error) {
	defer func() {
		if cause := recover(); cause != nil { // the browser throws, for example when the store is closed
			if strings.Contains(fmt.Sprint(cause), "QuotaExceededError") {
				err = ErrFull
				return
			}
			err = fmt.Errorf("artifactstore: %v", cause)
		}
	}()
	options := js.Global().Get("Object").New()
	options.Set("durability", "strict") // complete means that it is on the disk
	tx := d.db.Call("transaction", idbStoreName, mode, options)
	ch := make(chan error, 1)
	var once sync.Once
	settle := func(e error) { once.Do(func() { ch <- e }) }
	var state atomic.Int32
	var reqErr js.Value
	var callbacks []js.Func
	retain := func(fn js.Func) { callbacks = append(callbacks, fn) }
	release := func() {
		for _, fn := range callbacks {
			fn.Release()
		}
	}
	complete := js.FuncOf(func(js.Value, []js.Value) any { settle(nil); return nil })
	failed := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) > 0 && args[0].Truthy() {
			if target := args[0].Get("target"); target.Truthy() {
				if e := target.Get("error"); e.Truthy() {
					reqErr = e
				}
			}
		}
		return nil
	})
	aborted := js.FuncOf(func(js.Value, []js.Value) any {
		cause := tx.Get("error")
		if !cause.Truthy() {
			cause = reqErr
		}
		if isQuotaError(cause) {
			settle(ErrFull)
			return nil
		}
		settle(fmt.Errorf("artifactstore: the browser gave up: %s", reason(cause)))
		return nil
	})
	retain(complete)
	retain(failed)
	retain(aborted)
	tx.Set("oncomplete", complete)
	tx.Set("onerror", failed)
	tx.Set("onabort", aborted)
	claim := func() bool {
		if mode == "readwrite" {
			return state.CompareAndSwap(txWaiting, txCommitting)
		}
		return state.Load() != txTimedOut
	}
	work(tx.Call("objectStore", idbStoreName), retain, claim)
	timer := time.NewTimer(transactionWaitLimit)
	defer timer.Stop()
	select {
	case err = <-ch:
		release()
		return err
	case <-timer.C:
		if mode == "readwrite" && !state.CompareAndSwap(txWaiting, txTimedOut) {
			err = <-ch
			release()
			return err
		}
		state.Store(txTimedOut)
		func() { defer func() { _ = recover() }(); tx.Call("abort") }()
		go func() { <-ch; release() }()
		return fmt.Errorf("artifactstore: transaction timed out: %w", context.DeadlineExceeded)
	}
}

func bytesOf(array js.Value) []byte {
	out := make([]byte, array.Get("byteLength").Int())
	js.CopyBytesToGo(out, array)
	return out
}

func arrayOf(data []byte) js.Value {
	out := js.Global().Get("Uint8Array").New(len(data))
	js.CopyBytesToJS(out, data)
	return out
}

// toObject reads a stored value. Data is only copied when it is asked for.
func toObject(value js.Value, withData bool) (Object, error) {
	if value.Type() != js.TypeObject {
		return Object{}, fmt.Errorf("%w: stored file has no contents", kernel.ErrDamaged)
	}
	data := value.Get("data")
	if value.Get("mime").Type() != js.TypeString || !data.InstanceOf(js.Global().Get("Uint8Array")) {
		return Object{}, fmt.Errorf("%w: stored file has no contents", kernel.ErrDamaged)
	}
	out := Object{MIME: value.Get("mime").String(), Size: int64(data.Get("byteLength").Int())}
	if written, size := value.Get("written"), value.Get("size"); written.Type() == js.TypeNumber && size.Type() == js.TypeNumber {
		out.Written, out.Size = int64(written.Float()), int64(size.Float())
	}
	if withData {
		out.Data = bytesOf(data)
		if beside := value.Get("sealed"); beside.InstanceOf(js.Global().Get("Uint8Array")) {
			out.Sealed = bytesOf(beside)
		}
	}
	return out, nil
}

// Read implements Disk.
func (d *BrowserDisk) Read(id string) (*Object, error) {
	var out *Object
	var invalid error
	err := d.transaction("readonly", func(store js.Value, retain func(js.Func), claim func() bool) {
		read := js.FuncOf(func(_ js.Value, args []js.Value) any {
			if !claim() {
				return nil
			}
			value := args[0].Get("target").Get("result")
			if !value.Truthy() {
				return nil
			}
			object, err := toObject(value, true)
			if err != nil {
				invalid = err
				return nil
			}
			out = &object
			return nil
		})
		retain(read)
		store.Call("get", id).Set("onsuccess", read)
	})
	if err != nil {
		return nil, err
	}
	return out, invalid
}

// Swap implements Disk.
func (d *BrowserDisk) Swap(id string, old, next *Object) (bool, error) {
	done := false
	err := d.transaction("readwrite", func(store js.Value, retain func(js.Func), claim func() bool) {
		read := js.FuncOf(func(_ js.Value, args []js.Value) any {
			if !claim() {
				func() { defer func() { _ = recover() }(); store.Get("transaction").Call("abort") }()
				return nil
			}
			if !sameAs(args[0].Get("target").Get("result"), old) {
				return nil
			}
			done = true
			if next == nil {
				store.Call("delete", id)
				return nil
			}
			value := js.Global().Get("Object").New()
			value.Set("mime", next.MIME)
			value.Set("data", arrayOf(next.Data))
			if next.Sealed != nil {
				value.Set("sealed", arrayOf(next.Sealed))
			}
			value.Set("size", float64(next.Size))
			value.Set("written", float64(next.Written))
			store.Call("put", value, id)
			return nil
		})
		retain(read)
		store.Call("get", id).Set("onsuccess", read)
	})
	return done && err == nil, err
}

// sameAs reports whether a stored value is still old.
func sameAs(value js.Value, old *Object) bool {
	if !value.Truthy() || old == nil {
		return !value.Truthy() && old == nil
	}
	now, err := toObject(value, old.Data != nil)
	return err == nil && now.Size == old.Size && now.Written == old.Written &&
		(old.MIME == "" || now.MIME == old.MIME) && (old.Data == nil || bytes.Equal(now.Data, old.Data))
}

// List implements Disk.
func (d *BrowserDisk) List() (map[string]Object, error) {
	out := make(map[string]Object)
	var invalid error
	err := d.transaction("readonly", func(store js.Value, retain func(js.Func), claim func() bool) {
		next := js.FuncOf(func(_ js.Value, args []js.Value) any {
			if !claim() {
				return nil
			}
			cursor := args[0].Get("target").Get("result")
			if !cursor.Truthy() {
				return nil
			}
			if key := cursor.Get("key"); key.Type() != js.TypeString {
				invalid = errors.New("artifactstore: a stored file has an unreadable name")
			} else if object, err := toObject(cursor.Get("value"), false); err != nil {
				if errors.Is(err, kernel.ErrDamaged) {
					out[key.String()] = Object{}
				} else {
					invalid = err
				}
			} else {
				out[key.String()] = object
			}
			cursor.Call("continue")
			return nil
		})
		retain(next)
		store.Call("openCursor").Set("onsuccess", next)
	})
	if err != nil {
		return nil, err
	}
	return out, invalid
}

func storageManager() js.Value {
	navigator := js.Global().Get("navigator")
	if !navigator.Truthy() {
		return js.Undefined()
	}
	return navigator.Get("storage")
}

// Room implements Disk.
func (d *BrowserDisk) Room() (used, allowed int64, err error) {
	storage := storageManager()
	if !storage.Truthy() || !storage.Get("estimate").Truthy() {
		return 0, 0, nil
	}
	estimate, err := await(storage.Call("estimate"))
	if err != nil {
		return 0, 0, err
	}
	if estimate.Get("usage").Type() != js.TypeNumber || estimate.Get("quota").Type() != js.TypeNumber {
		return 0, 0, nil
	}
	return int64(estimate.Get("usage").Float()), int64(estimate.Get("quota").Float()), nil
}

// Persist implements Disk.
func (d *BrowserDisk) Persist() (bool, error) {
	storage := storageManager()
	if !storage.Truthy() || !storage.Get("persist").Truthy() {
		return false, nil
	}
	granted, err := await(storage.Call("persisted"))
	if err == nil && !granted.Truthy() {
		granted, err = await(storage.Call("persist"))
	}
	return err == nil && granted.Truthy(), err
}

func webLocks() (js.Value, error) {
	navigator := js.Global().Get("navigator")
	if !navigator.Truthy() || !navigator.Get("locks").Truthy() {
		return js.Undefined(), errors.New("artifactstore: the browser has no locks")
	}
	return navigator.Get("locks"), nil
}

// holding asks for a lock and runs work while it has it. Work gets false when ifAvailable is set and
// somebody else has the lock.
func holding(name, mode string, ifAvailable bool, work func(got bool)) error {
	return holdingContext(context.Background(), name, mode, ifAvailable, work)
}

// holdingContext is holding bounded by ctx while waiting to acquire the lock. Once the lock is
// granted, work runs to completion; a grant that arrives after ctx ended is released at once.
func holdingContext(ctx context.Context, name, mode string, ifAvailable bool, work func(got bool)) (err error) {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	locks, err := webLocks()
	if err != nil {
		return err
	}
	options := js.Global().Get("Object").New()
	options.Set("mode", mode)
	options.Set("ifAvailable", ifAvailable)
	var stop js.Value
	if !ifAvailable && ctx != nil && ctx.Done() != nil {
		if abortCtor := js.Global().Get("AbortController"); abortCtor.Truthy() {
			stop = abortCtor.New()
			options.Set("signal", stop.Get("signal"))
		}
	}
	acquiredCh, settled := make(chan struct{}), make(chan error, 1)
	var acqOnce, setOnce sync.Once
	var stateMu sync.Mutex
	var acquired, abandoned bool
	var held js.Func
	granted := js.FuncOf(func(_ js.Value, args []js.Value) any {
		stateMu.Lock()
		if abandoned {
			stateMu.Unlock()
			return js.Undefined()
		}
		acquired = true
		stateMu.Unlock()
		got := len(args) > 0 && args[0].Truthy()
		held = js.FuncOf(func(_ js.Value, args []js.Value) any {
			release := args[0]
			acqOnce.Do(func() { close(acquiredCh) })
			go func() {
				defer release.Invoke()
				work(got)
			}()
			return nil
		})
		return js.Global().Get("Promise").New(held)
	})
	done := js.FuncOf(func(js.Value, []js.Value) any { setOnce.Do(func() { settled <- nil }); return nil })
	failed := js.FuncOf(func(_ js.Value, args []js.Value) any {
		setOnce.Do(func() { settled <- errors.New(reason(args...)) })
		return nil
	})
	releaseFuncs := func() {
		granted.Release()
		done.Release()
		failed.Release()
		if held.Truthy() {
			held.Release()
		}
	}
	defer func() {
		if cause := recover(); cause != nil {
			releaseFuncs()
			err = fmt.Errorf("artifactstore: %v", cause)
		}
	}()
	locks.Call("request", name, options, granted).Call("then", done, failed)
	select {
	case <-acquiredCh:
		err = <-settled
		releaseFuncs()
		return err
	case err = <-settled:
		releaseFuncs()
		return err
	case <-ctx.Done():
		stateMu.Lock()
		if acquired {
			stateMu.Unlock()
			err = <-settled
			releaseFuncs()
			return err
		}
		abandoned = true
		stateMu.Unlock()
		if stop.Truthy() {
			func() { defer func() { _ = recover() }(); stop.Call("abort") }()
		}
		go func() { <-settled; releaseFuncs() }()
		return ctx.Err()
	}
}

// attend counts this window among those that are open, until it closes.
func attend() error {
	if _, err := webLocks(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), attendWaitLimit)
	defer cancel()
	var mu sync.Mutex
	var counted, abandoned bool
	gotOpen := make(chan struct{})
	openDone := make(chan error, 1)
	var failed error
	err := holdingContext(ctx, gateLock, "shared", false, func(bool) {
		openCtx, cancelOpen := context.WithCancel(ctx)
		defer cancelOpen()
		go func() {
			openDone <- holdingContext(openCtx, openLock, "shared", false, func(bool) {
				mu.Lock()
				if abandoned {
					mu.Unlock()
					return
				}
				counted = true
				close(gotOpen)
				mu.Unlock()
				select {} // the browser takes the lock back when the window closes
			})
		}()
		select {
		case <-gotOpen:
		case openErr := <-openDone:
			failed = openErr
		case <-ctx.Done():
			mu.Lock()
			if !counted {
				abandoned = true
				failed = ctx.Err()
			}
			mu.Unlock()
		}
	})
	if err != nil {
		return errors.Join(err, failed)
	}
	mu.Lock()
	ok := counted
	mu.Unlock()
	if !ok {
		if failed != nil {
			return failed
		}
		return context.DeadlineExceeded
	}
	return nil
}

// Alone implements Disk.
func (d *BrowserDisk) Alone(work func() error) error {
	if !d.attended {
		return kernel.ErrOpenElsewhere // it cannot be known
	}
	var failed error
	err := holding(gateLock, "exclusive", true, func(got bool) {
		if !got {
			failed = kernel.ErrOpenElsewhere
			return
		}
		windows, err := openWindows()
		switch {
		case err != nil:
			failed = err
		case windows != 1:
			failed = kernel.ErrOpenElsewhere
		default:
			failed = work()
		}
	})
	return errors.Join(err, failed)
}

func openWindows() (int, error) {
	locks, err := webLocks()
	if err != nil {
		return 0, err
	}
	state, err := await(locks.Call("query"))
	if err != nil {
		return 0, err
	}
	windows, held := 0, state.Get("held")
	for i := range held.Length() {
		if held.Index(i).Get("name").String() == openLock {
			windows++
		}
	}
	return windows, nil
}
