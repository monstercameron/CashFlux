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
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/idbwait"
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
	mu            sync.Mutex
	db            js.Value
	dbClosed      bool
	explicitClose bool
	onClose       js.Func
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
	disk := &BrowserDisk{}
	disk.mu.Lock()
	disk.attachLocked(store.db)
	disk.mu.Unlock()
	disk.attended = attend() == nil
	return disk, nil
}

func (d *BrowserDisk) attachLocked(opened js.Value) {
	if d.onClose.Truthy() {
		d.onClose.Release()
		d.onClose = js.Func{}
	}
	d.db = opened
	d.dbClosed = false
	if !opened.Truthy() {
		return
	}
	fn := js.FuncOf(func(js.Value, []js.Value) any {
		d.mu.Lock()
		if d.db.Equal(opened) {
			d.dbClosed = true
		}
		d.mu.Unlock()
		return nil
	})
	d.onClose = fn
	func() {
		defer func() { _ = recover() }()
		opened.Set("onclose", fn)
	}()
}

func (d *BrowserDisk) handle(forceReopen bool) (js.Value, error) {
	d.mu.Lock()
	conn, closed, explicit := d.db, d.dbClosed, d.explicitClose
	d.mu.Unlock()
	if explicit {
		return conn, nil
	}
	if !forceReopen && !closed && conn.Truthy() {
		return conn, nil
	}
	store, err := OpenIDB()
	if err != nil {
		return js.Value{}, err
	}
	d.mu.Lock()
	if d.explicitClose {
		d.mu.Unlock()
		func() { defer func() { _ = recover() }(); store.db.Call("close") }()
		return js.Value{}, errors.New("artifactstore: database closed")
	}
	d.attachLocked(store.db)
	cur := d.db
	d.mu.Unlock()
	return cur, nil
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
	if d == nil {
		return
	}
	d.mu.Lock()
	conn := d.db
	d.explicitClose = true
	d.dbClosed = true
	if d.onClose.Truthy() {
		d.onClose.Release()
		d.onClose = js.Func{}
	}
	d.mu.Unlock()
	if !conn.Truthy() {
		return
	}
	defer func() { _ = recover() }()
	conn.Call("close")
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

func txCauseErr(cause any) error {
	if jsErr, ok := cause.(js.Error); ok && isQuotaError(jsErr.Value) {
		return ErrFull
	}
	if strings.Contains(fmt.Sprint(cause), "QuotaExceededError") {
		return ErrFull
	}
	return fmt.Errorf("artifactstore: %v", cause)
}

func mapDiskTxError(cause js.Value, recovered any, _ string) error {
	if recovered != nil {
		return txCauseErr(recovered)
	}
	if isQuotaError(cause) {
		return ErrFull
	}
	return fmt.Errorf("artifactstore: the browser gave up: %s", reason(cause))
}

func isClosingError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "InvalidStateError") || strings.Contains(msg, "database connection is closing")
}

// transaction runs work on the store in one transaction and waits until that is complete.
// claim transitions a readwrite transaction past its wait window before it issues a write,
// so a slow commit is never reported as failed while the browser still saves it, and a late
// callback after a wait timeout never writes.
func (d *BrowserDisk) transaction(mode string, work func(store js.Value, on func(func(js.Value, []js.Value)) js.Func, claim func() bool)) error {
	ctx, cancel := context.WithTimeout(context.Background(), transactionWaitLimit)
	defer cancel()
	conn, err := d.handle(false)
	if err != nil {
		return err
	}
	run := func(c js.Value) error {
		return idbwait.Transaction(ctx, idbwait.TxOpts{
			DB:         c,
			Store:      idbStoreName,
			Mode:       mode,
			Durability: "strict",
			WaitCommit: true,
			MapError:   mapDiskTxError,
		}, func(tx *idbwait.Tx) {
			work(tx.Store, tx.On, tx.Claim)
		})
	}
	err = run(conn)
	if err != nil && isClosingError(err) {
		d.mu.Lock()
		explicit := d.explicitClose
		d.mu.Unlock()
		if !explicit {
			fresh, reopenErr := d.handle(true)
			if reopenErr != nil {
				return reopenErr
			}
			err = run(fresh)
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("artifactstore: transaction timed out: %w", err)
	}
	return err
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
	err := d.transaction("readonly", func(store js.Value, on func(func(js.Value, []js.Value)) js.Func, claim func() bool) {
		read := on(func(_ js.Value, args []js.Value) {
			if !claim() {
				return
			}
			value := args[0].Get("target").Get("result")
			if !value.Truthy() {
				return
			}
			object, err := toObject(value, true)
			if err != nil {
				invalid = err
				return
			}
			out = &object
		})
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
	err := d.transaction("readwrite", func(store js.Value, on func(func(js.Value, []js.Value)) js.Func, claim func() bool) {
		read := on(func(_ js.Value, args []js.Value) {
			if !claim() {
				func() { defer func() { _ = recover() }(); store.Get("transaction").Call("abort") }()
				return
			}
			if !sameAs(args[0].Get("target").Get("result"), old) {
				return
			}
			done = true
			if next == nil {
				store.Call("delete", id)
				return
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
		})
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
	err := d.transaction("readonly", func(store js.Value, on func(func(js.Value, []js.Value)) js.Func, claim func() bool) {
		next := on(func(_ js.Value, args []js.Value) {
			if !claim() {
				return
			}
			cursor := args[0].Get("target").Get("result")
			if !cursor.Truthy() {
				return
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
		})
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
