// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"strings"
	"syscall/js"
	"testing"
	"time"

	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestSettingsDeviceOfflineRowShowsAndUpdates(t *testing.T) {
	restoreNav := setTestProperty(t, "navigator", js.Global().Call("eval", `({
		storage: {
			_persisted: false,
			_answer: false,
			persisted() { return Promise.resolve(this._persisted); },
			persist() { this._persisted = this._answer; return Promise.resolve(this._answer); }
		}
	})`))
	defer restoreNav()
	lsRemove(lastingAskedKey)
	t.Cleanup(func() { lsRemove(lastingAskedKey) })

	f := render.New(t)
	t.Cleanup(func() {
		f.Render(Body())
		f.Stabilize()
		f.Cleanup()
	})
	f.Render(Body(uic.CreateElement(settingsDeviceOfflineRow, struct{}{})))
	f.Stabilize()

	if !waitUntilWASM(t, f, 2*time.Second, func() bool {
		return strings.Contains(f.Text(), "Your browser has not promised to keep your data when space runs low,")
	}) {
		t.Fatalf("missing initial lasting/offline sentence, got %q", f.Text())
	}

	btn := cloudTestID(f, "button", "data-ask-lasting")
	if btn == nil {
		t.Fatal("expected Ask the browser button")
	}
	btn.Click()
	if !waitUntilWASM(t, f, 2*time.Second, func() bool {
		return strings.Contains(f.Text(), "Your browser did not agree to keep your data when space runs low,")
	}) {
		t.Fatalf("expected refused sentence after click, got %q", f.Text())
	}

	js.Global().Get("navigator").Get("storage").Set("_answer", true)
	btn = cloudTestID(f, "button", "data-ask-lasting")
	if btn == nil {
		t.Fatal("expected Ask again button")
	}
	btn.Click()
	if !waitUntilWASM(t, f, 2*time.Second, func() bool {
		return strings.Contains(f.Text(), "Your browser has promised to keep your data when space runs low,")
	}) {
		t.Fatalf("expected granted sentence after retry, got %q", f.Text())
	}
	if cloudTestID(f, "button", "data-ask-lasting") != nil {
		t.Fatal("ask button should disappear once lasting storage is granted")
	}
}

func setTestProperty(t *testing.T, name string, val js.Value) func() {
	t.Helper()
	global := js.Global()
	obj := js.Global().Get("Object")
	prev := obj.Call("getOwnPropertyDescriptor", global, name)
	desc := obj.New()
	desc.Set("value", val)
	desc.Set("configurable", true)
	desc.Set("writable", true)
	obj.Call("defineProperty", global, name, desc)
	return func() {
		if prev.Truthy() {
			obj.Call("defineProperty", global, name, prev)
		} else {
			js.Global().Get("Reflect").Call("deleteProperty", global, name)
		}
	}
}
