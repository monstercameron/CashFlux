// SPDX-License-Identifier: MIT

//go:build js && wasm

// Package browserdisk is the keep.Disk of the browser: the encrypted storage that the current app uses,
// under the same names.
package browserdisk

import (
	"context"
	"errors"
	"sync/atomic"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/keyring"
	"github.com/monstercameron/CashFlux/internal/saved"
)

// Disk is the browser's storage. Call browserstore.Init before it is used.
type Disk struct{}

var _ keep.Disk = Disk{}

// named returns err in the words of keep.Disk.
func named(err error) error {
	switch {
	case errors.Is(err, atrest.ErrRecordChanged):
		return errors.Join(keep.ErrChanged, err)
	case errors.Is(err, atrest.ErrLocked):
		return errors.Join(keep.ErrLocked, err)
	case errors.Is(err, atrest.ErrNewer):
		return errors.Join(keep.ErrNewer, err)
	}
	return keep.Named(err)
}

// Read is that of keep.Disk.
func (Disk) Read(ctx context.Context, names, prefixes []string) (keep.Contents, error) {
	if erasing() {
		return keep.Contents{}, keep.ErrErased
	}
	if browserstore.InitError() == nil && browserstore.Locked() {
		return keep.Contents{}, keep.ErrLocked
	}
	if err := browserstore.InitError(); err != nil {
		return keep.Contents{}, named(err)
	}
	snapshot, err := browserstore.ReadSecureSnapshotContext(ctx, names, prefixes)
	if err != nil {
		return keep.Contents{}, named(err)
	}
	for name, err := range snapshot.Errors {
		if isKeyError(err) {
			return keep.Contents{}, named(err)
		}
		if errors.Is(err, atrest.ErrNewer) {
			snapshot.Errors[name] = errors.Join(keep.ErrNewer, err)
		}
	}
	return keep.Contents{Values: snapshot.Values, Errors: snapshot.Errors, Stored: snapshot.EncodedRecord, Source: snapshot}, nil
}

// isKeyError reports whether err is a key or lock failure rather than damage to one record.
func isKeyError(err error) bool {
	return errors.Is(err, atrest.ErrLocked) ||
		errors.Is(err, atrest.ErrKeyMismatch) ||
		errors.Is(err, atrest.ErrKeyStateChanged) ||
		errors.Is(err, atrest.ErrRecoveryRequired) ||
		errors.Is(err, atrest.ErrMissingDeviceKey) ||
		errors.Is(err, atrest.ErrInvalidKeyState) ||
		errors.Is(err, keyring.ErrInvalidKey) ||
		errors.Is(err, keyring.ErrUnwrapFailed)
}

// Write is that of keep.Disk. The storage reports success only after its transaction has completed, and
// after a transaction that never ended it refuses everything until the page is loaded again. It has a limit
// of its own: if ctx ended the wait, a write could still happen that nobody knows of.
func (Disk) Write(_ context.Context, values, expected map[string]string) error {
	if erasing() {
		return keep.ErrErased
	}
	writeOnce := func() error {
		done := make(chan error, 1)
		browserstore.SetSecureBatch(values, expected, func(err error) { done <- err })
		return <-done
	}
	rawErr := writeOnce()
	// After the browser cleared all site data (both data and key stores) while no passcode was set,
	// clicking "Save it here again" writes a fresh household onto empty storage. Re-initialize a
	// fresh device key ONLY when the store and key store are both empty and App Lock was off.
	if errors.Is(rawErr, atrest.ErrKeyStateChanged) && values[saved.DatasetKey] != "" && expected[saved.DatasetKey] == "" {
		if reopenErr := browserstore.ReopenEmptyDeviceKey(); reopenErr == nil {
			rawErr = writeOnce()
		}
	}
	err := named(rawErr)
	if err == nil && isEraseWrite(values) {
		eraseSent.Store(true)
		eraseNoted.Store(true)
		broadcastErase()
	}
	return err
}

func isEraseWrite(values map[string]string) bool {
	raw, hasDS := values[saved.DatasetKey]
	list, hasWS := values[saved.WorkspacesKey]
	return hasDS && raw == "" && hasWS && list == ""
}

// Repair is that of keep.Disk.
func (Disk) Repair(ctx context.Context, values map[string]string, read keep.Contents, same []string) error {
	if erasing() {
		return keep.ErrErased
	}
	snapshot, ok := read.Source.(browserstore.SecureSnapshot)
	if !ok {
		return keep.ErrChanged
	}
	done := make(chan error, 1)
	browserstore.SetSecureSnapshotBatchContext(ctx, values, snapshot, same, func(err error) { done <- err })
	return named(<-done)
}

// Reload loads the page again, which brings the newest CashFlux.
func Reload() { js.Global().Get("location").Call("reload") }

// look is how often the app looks for changes that no command has made.
const look = 10 * time.Second

// erasePendingKey is written to localStorage when erasing this device begins.
const (
	erasePendingKey  = "cashflux:erase-in-progress"
	eraseChannelName = "cashflux:erase"
)

var (
	// eraseNoted latches in memory once this window sees the erase marker or hears an erase message, so
	// it stays stopped even after erase-device.html removes the localStorage marker.
	eraseNoted atomic.Bool
	// eraseSent is true in the window that initiated the erase, so it leaves for #start=<ticket> rather
	// than redirecting itself to #wait.
	eraseSent atomic.Bool
	// leaveToWait redirects another open tab to erase-device.html#wait so it releases IndexedDB handles.
	leaveToWait = func() {
		loc := js.Global().Get("location")
		if !loc.Truthy() || loc.Get("replace").Type() != js.TypeFunction {
			return
		}
		target := "/erase-device.html#wait"
		urlCtor, doc := js.Global().Get("URL"), js.Global().Get("document")
		if urlCtor.Truthy() && doc.Truthy() {
			if base := doc.Get("baseURI"); base.Type() == js.TypeString && base.String() != "" {
				target = urlCtor.New("./erase-device.html#wait", base.String()).Get("href").String()
			}
		}
		loc.Call("replace", target)
	}
)

func markerSet() bool {
	storage := js.Global().Get("localStorage")
	if !storage.Truthy() || storage.Get("getItem").Type() != js.TypeFunction {
		return false
	}
	got := storage.Call("getItem", erasePendingKey)
	return got.Type() == js.TypeString && got.String() != ""
}

// erasing reports whether erasing this device is known to have begun in this or another window.
func erasing() bool {
	if eraseNoted.Load() {
		return true
	}
	if markerSet() {
		eraseNoted.Store(true)
		return true
	}
	return false
}

func broadcastErase() {
	ctor := js.Global().Get("BroadcastChannel")
	if !ctor.Truthy() || ctor.Type() != js.TypeFunction {
		return
	}
	defer func() { _ = recover() }()
	ch := ctor.New(eraseChannelName)
	ch.Call("postMessage", "erase")
	ch.Call("close")
}

func listenEraseChannel(ctx context.Context, onErase func()) {
	ctor := js.Global().Get("BroadcastChannel")
	if !ctor.Truthy() || ctor.Type() != js.TypeFunction {
		return
	}
	defer func() { _ = recover() }()
	ch := ctor.New(eraseChannelName)
	listen(ch, "message", func(event js.Value) {
		if event.Get("data").Type() == js.TypeString && event.Get("data").String() == "erase" {
			onErase()
		}
	})
	go func() {
		<-ctx.Done()
		defer func() { _ = recover() }()
		ch.Call("close")
	}()
}

// Cache keeps small non-household records in memory inside place and drops them
// whenever another window writes to them. Call it right after browserstore.Init,
// before place is opened or read.
func Cache(place *keep.Place, names ...string) {
	for _, name := range names {
		key := name
		browserstore.Watch(key, func(string, bool) { place.Forget(key) })
	}
	bypass := func(name string) bool {
		return browserstore.InitError() != nil || browserstore.Locked() || browserstore.ReadError(name) != nil
	}
	place.KeepCached(bypass, names...)
}

// Attach connects a Keeper with the window: it looks at the other windows, saves when this one goes out
// of view, and warns when it closes with something unsaved.
func Attach(ctx context.Context, keeper *keep.Keeper) {
	stopForErase := func() {
		eraseNoted.Store(true)
		keeper.Stop()
		if !eraseSent.Load() {
			leaveToWait()
		}
	}
	if erasing() {
		stopForErase()
	}
	for _, name := range []string{saved.GenerationKey, saved.DatasetKey} {
		browserstore.Watch(name, func(string, bool) { go func() { _ = keeper.Elsewhere(ctx) }() })
	}
	window, document := js.Global(), js.Global().Get("document")
	listen(window, "storage", func(event js.Value) {
		if event.Get("key").Type() == js.TypeString && event.Get("key").String() == erasePendingKey && event.Get("newValue").Truthy() {
			stopForErase()
		}
	})
	listenEraseChannel(ctx, stopForErase)
	listen(document, "visibilitychange", func(js.Value) {
		if document.Get("visibilityState").String() == "hidden" {
			go func() {
				_ = keeper.Save(ctx)
				_ = keeper.Tidy(ctx)
			}()
			return
		}
		go func() { _ = keeper.Elsewhere(ctx) }()
	})
	listen(window, "pagehide", func(js.Value) { go func() { _ = keeper.Save(ctx) }() })
	listen(window, "beforeunload", func(event js.Value) {
		if keeper.Leave() {
			event.Call("preventDefault")
			event.Set("returnValue", true)
		}
	})
	go func() {
		for range time.Tick(look) {
			if ctx.Err() != nil {
				return
			}
			if keeper.Status().State == settings.SavingQuiet {
				_ = keeper.Save(ctx)
			}
		}
	}()
}

// listen is for as long as the page is there.
func listen(on js.Value, event string, do func(event js.Value)) {
	on.Call("addEventListener", event, js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) > 0 {
			do(args[0])
		}
		return nil
	}))
}
