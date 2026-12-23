// SPDX-License-Identifier: MIT

//go:build js && wasm

// Package likebrowser lets net/http use fetch in a test that runs in Node, as it does in a browser. It
// is for tests only: net/http looks once, when it starts, and turns fetch off in Node. This package
// starts before it, because Go starts packages in the order of their paths as soon as what they import
// has started.
package likebrowser

import "syscall/js"

var real = js.Global().Get("process")

func init() {
	if real.IsUndefined() {
		return
	}
	object := js.Global().Get("Object")
	other := object.Call("create", real)
	object.Call("defineProperty", other, "argv0", map[string]any{"value": "browser"})
	js.Global().Set("process", other)
}

// Done puts everything back. A test calls it when all packages have started.
func Done() {
	if !real.IsUndefined() {
		js.Global().Set("process", real)
	}
}
