// SPDX-License-Identifier: MIT

//go:build js && wasm

package main

import (
	"io"
	"sync"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/websync"
)

type blockingDrawer struct {
	mu      sync.Mutex
	started chan struct{}
	release chan struct{}
	hits    int
}

func (d *blockingDrawer) Get(string) (string, error) {
	d.mu.Lock()
	d.hits++
	started, release := d.started, d.release
	d.mu.Unlock()
	if started != nil {
		select {
		case started <- struct{}{}:
		default:
		}
	}
	if release != nil {
		<-release
	}
	return "", nil
}

func (d *blockingDrawer) Set(map[string]string) error { return nil }

func (d *blockingDrawer) reset() (started chan struct{}, release chan struct{}) {
	started = make(chan struct{}, 1)
	release = make(chan struct{})
	d.mu.Lock()
	d.started, d.release = started, release
	d.mu.Unlock()
	return started, release
}

// Regression test for #909: browser event callbacks in attachSyncListeners must
// return immediately without waiting for saved data (Drawer.Get / IndexedDB).
func TestAttachSyncListenersNeverBlockCallbacks(t *testing.T) {
	state, err := appstate.New(io.Discard, true)
	if err != nil {
		t.Fatal(err)
	}
	drawer := &blockingDrawer{}
	syncer := websync.New(websync.Options{
		App:         state,
		Tab:         connection.NewTab(connection.Ports{}),
		Drawer:      drawer,
		AllowUpload: true,
		After:       func(time.Duration, func()) {},
	})
	t.Cleanup(syncer.Close)

	win := js.Global()
	winHandlers := map[string]js.Value{}
	docHandlers := map[string]js.Value{}
	prevWinAdd := win.Get("addEventListener")
	winAdd := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) >= 2 {
			winHandlers[args[0].String()] = args[1]
		}
		return nil
	})
	win.Set("addEventListener", winAdd)
	t.Cleanup(func() {
		win.Set("addEventListener", prevWinAdd)
		winAdd.Release()
	})

	prevDoc := win.Get("document")
	doc := win.Get("Object").New()
	doc.Set("visibilityState", "hidden")
	docAdd := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) >= 2 {
			docHandlers[args[0].String()] = args[1]
		}
		return nil
	})
	doc.Set("addEventListener", docAdd)
	win.Set("document", doc)
	t.Cleanup(func() {
		win.Set("document", prevDoc)
		docAdd.Release()
	})

	prevNav := win.Get("navigator")
	nav := win.Get("Object").New()
	nav.Set("onLine", true)
	win.Set("navigator", nav)
	t.Cleanup(func() { win.Set("navigator", prevNav) })

	attachSyncListeners(syncer)

	invokeAndCheck := func(name string, cb js.Value, before func()) {
		t.Helper()
		if !cb.Truthy() {
			t.Fatalf("missing %s listener", name)
		}
		started, release := drawer.reset()
		if before != nil {
			before()
		}
		returned := make(chan struct{})
		go func() {
			cb.Invoke()
			close(returned)
		}()
		select {
		case <-returned:
		case <-time.After(2 * time.Second):
			close(release)
			t.Fatalf("%s callback blocked waiting for Drawer.Get", name)
		}
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			close(release)
			t.Fatalf("%s callback never reached Drawer.Get in background", name)
		}
		close(release)
	}

	invokeAndCheck("online", winHandlers["online"], nil)
	invokeAndCheck("visibilitychange(visible)", docHandlers["visibilitychange"], func() {
		doc.Set("visibilityState", "visible")
	})
}
