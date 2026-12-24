// SPDX-License-Identifier: MIT

//go:build js && wasm

package stopgap

import (
	"strings"
	"syscall/js"
)

// HasURLHash reports whether window.location currently has a non-empty #hash fragment.
//
// Temporary until GoWebFrameWerks exposes location hash lookup for staging bypass:
// https://github.com/monstercameron/CashFlux/issues/295
func HasURLHash() bool {
	loc := js.Global().Get("location")
	return !loc.IsUndefined() && !loc.IsNull() && loc.Get("hash").String() != ""
}

// ScrollToURLHash scrolls the element matching window.location.hash into view and focuses it.
//
// Temporary until GoWebFrameWerks handles deferred fragment scrolling after staged commits:
// https://github.com/monstercameron/CashFlux/issues/295
func ScrollToURLHash() {
	loc := js.Global().Get("location")
	if loc.IsUndefined() || loc.IsNull() {
		return
	}
	hash := strings.TrimPrefix(loc.Get("hash").String(), "#")
	if hash == "" {
		return
	}
	doc := js.Global().Get("document")
	if doc.IsUndefined() || doc.IsNull() {
		return
	}
	el := doc.Call("getElementById", hash)
	if el.IsUndefined() || el.IsNull() {
		return
	}
	el.Call("scrollIntoView")
	if focus := el.Get("focus"); focus.Type() == js.TypeFunction {
		el.Call("focus")
	}
}
