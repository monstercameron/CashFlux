// SPDX-License-Identifier: MIT

//go:build js && wasm

package stopgap

import (
	"syscall/js"

	"github.com/monstercameron/GoWebFrameWerks/h"
)

// OpenMenuSupported reports whether OpenMenu can activate a lazily mounted menu trigger.
//
// Temporary until GoWebFrameWidgets supports lazy Menu item construction:
// https://github.com/monstercameron/CashFlux/issues/295
const OpenMenuSupported = true

// OpenMenu focuses the trigger button inside el and activates it with key ("ArrowDown", "ArrowUp",
// or ""/"click"/"Enter"/"Space").
//
// Temporary until GoWebFrameWidgets supports lazy Menu item construction:
// https://github.com/monstercameron/CashFlux/issues/295
func OpenMenu(el *h.ElRef, key string) {
	if el == nil {
		return
	}
	btn := el.Find("button")
	if btn == nil {
		return
	}
	btn.Focus()
	val, ok := btn.JS()
	if !ok || val.IsUndefined() || val.IsNull() {
		return
	}
	if key == "ArrowDown" || key == "ArrowUp" {
		init := js.Global().Get("Object").New()
		init.Set("key", key)
		init.Set("bubbles", true)
		init.Set("cancelable", true)
		evt := js.Global().Get("KeyboardEvent").New("keydown", init)
		val.Call("dispatchEvent", evt)
		return
	}
	val.Call("click")
}
