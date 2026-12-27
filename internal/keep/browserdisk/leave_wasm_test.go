// SPDX-License-Identifier: MIT

//go:build js && wasm

package browserdisk

import (
	"context"
	"regexp"
	"strings"
	"syscall/js"
	"testing"
	"time"
)

func setGlobal(t *testing.T, name string, value js.Value) {
	t.Helper()
	global := js.Global()
	obj := global.Get("Object")
	desc := obj.Call("getOwnPropertyDescriptor", global, name)
	t.Cleanup(func() {
		if desc.Truthy() {
			obj.Call("defineProperty", global, name, desc)
		} else {
			global.Get("Reflect").Call("deleteProperty", global, name)
		}
	})
	obj.Call("defineProperty", global, name, map[string]any{"configurable": true, "writable": true, "value": value})
}

func TestLeave(t *testing.T) {
	origReplace := replaceLocation
	t.Cleanup(func() { replaceLocation = origReplace })

	var navigated []string
	replaceLocation = func(target string) { navigated = append(navigated, target) }

	t.Run("writes ticket and redirects with baseURI", func(t *testing.T) {
		navigated = nil
		storage := js.Global().Call("eval", "(() => { const m = new Map(); return { setItem: (k, v) => m.set(k, v), getItem: (k) => m.get(k) ?? null }; })()")
		setGlobal(t, "localStorage", storage)
		setGlobal(t, "document", js.Global().Call("eval", "({baseURI: 'https://cashflux.example/app/'})"))

		got, err := Leave(t.Context())
		if err != nil {
			t.Fatalf("Leave failed: %v", err)
		}
		ticket := storage.Call("getItem", eraseMarker).String()
		if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(ticket) {
			t.Fatalf("ticket = %q, want 32 hex chars", ticket)
		}
		want := "https://cashflux.example/app/erase-device.html#start=" + ticket
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
		if len(navigated) != 1 || navigated[0] != want {
			t.Errorf("navigated = %v, want [%q]", navigated, want)
		}
	})

	t.Run("falls back to root path without baseURI", func(t *testing.T) {
		navigated = nil
		storage := js.Global().Call("eval", "(() => { const m = new Map(); return { setItem: (k, v) => m.set(k, v), getItem: (k) => m.get(k) ?? null }; })()")
		setGlobal(t, "localStorage", storage)
		setGlobal(t, "document", js.Undefined())

		got, err := Leave(t.Context())
		if err != nil {
			t.Fatalf("Leave failed: %v", err)
		}
		ticket := storage.Call("getItem", eraseMarker).String()
		want := "/erase-device.html#start=" + ticket
		if got != want || len(navigated) != 1 || navigated[0] != want {
			t.Errorf("got %q, navigated %v, want %q", got, navigated, want)
		}
	})

	t.Run("refuses without localStorage", func(t *testing.T) {
		navigated = nil
		setGlobal(t, "localStorage", js.Undefined())

		if got, err := Leave(t.Context()); err == nil || got != "" || len(navigated) != 0 {
			t.Errorf("got %q, %v, navigated %v; want error and no redirect", got, err, navigated)
		}
	})

	t.Run("recovers when localStorage throws", func(t *testing.T) {
		navigated = nil
		storage := js.Global().Call("eval", "({setItem: () => { throw Error('blocked') }})")
		setGlobal(t, "localStorage", storage)

		got, err := Leave(t.Context())
		if err == nil || !strings.Contains(err.Error(), "coordinate open tabs") || got != "" || len(navigated) != 0 {
			t.Errorf("got %q, %v, navigated %v; want recovered error and no redirect", got, err, navigated)
		}
	})
}

func TestWasErased(t *testing.T) {
	storage := js.Global().Call("eval", "(() => { const m = new Map(); return { setItem: (k, v) => m.set(k, v), getItem: (k) => m.get(k) ?? null, removeItem: (k) => m.delete(k) }; })()")
	setGlobal(t, "localStorage", storage)
	if WasErased() {
		t.Error("WasErased() = true with empty localStorage, want false")
	}
	storage.Call("setItem", erasedFlag, "0")
	if WasErased() {
		t.Error("WasErased() = true when flag is 0, want false")
	}
	storage.Call("setItem", erasedFlag, "1")
	if !WasErased() {
		t.Error("WasErased() = false when flag is 1, want true")
	}
	setGlobal(t, "localStorage", js.Undefined())
	if WasErased() {
		t.Error("WasErased() = true without localStorage, want false")
	}
}

// The browser can take longer to delete the shared files than leaving waits. Its answer then finds a
// handler that is still there.
func TestDeletingSharedFilesAnswersLate(t *testing.T) {
	console, said := js.Global().Get("console"), ""
	before := console.Get("error")
	listen := js.FuncOf(func(_ js.Value, args []js.Value) any { said += args[0].String(); return nil })
	defer listen.Release()
	console.Set("error", listen)
	defer console.Set("error", before)
	caches := js.Global().Call("eval", "(() => { let end; return { delete: () => new Promise((yes) => { end = yes }), end: () => end(true) } })()")
	setGlobal(t, "caches", caches)
	ctx, leave := context.WithCancel(t.Context())
	leave()
	deleteShareCache(ctx)
	caches.Call("end")
	time.Sleep(20 * time.Millisecond)
	if said != "" {
		t.Errorf("the console says %q", said)
	}
}
