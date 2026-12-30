// SPDX-License-Identifier: MIT

//go:build js && wasm

package stopgap

import (
	"strconv"
	"syscall/js"
)

var (
	heightHeld  bool
	heightFrame = js.FuncOf(func(js.Value, []js.Value) any {
		releasePageHeight()
		return nil
	})
)

// HoldPageHeight keeps the document as high as it is while the page in it is put away. Otherwise the browser
// moves to the top, and the router remembers that as the place to return to. It ends when the router
// places the next page, or with the next frame.
//
// Temporary until the router saves the position first:
// https://github.com/monstercameron/GoWebFrameWerks/issues/301
func HoldPageHeight() {
	root, frame := pageRoot(), js.Global().Get("requestAnimationFrame")
	if root.IsUndefined() || heightHeld || frame.Type() != js.TypeFunction {
		return
	}
	heightHeld = true
	root.Get("style").Set("minHeight", strconv.Itoa(root.Get("scrollHeight").Int())+"px")
	js.Global().Call("requestAnimationFrame", heightFrame)
}

func releasePageHeight() {
	if heightHeld {
		heightHeld = false
		pageRoot().Get("style").Set("minHeight", "")
	}
}

// pageRoot is the html element, or undefined outside a browser.
func pageRoot() js.Value {
	doc := js.Global().Get("document")
	if doc.Type() != js.TypeObject {
		return js.Undefined()
	}
	return doc.Get("documentElement")
}
