// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import "syscall/js"

// setOverlayShown shows or hides an overlay that stays in the document between
// uses. A hidden dialog must not claim to be modal: the stylesheet locks page
// scrolling while any modal dialog is present, whether or not it is visible.
func setOverlayShown(overlay, dialog js.Value, shown bool) {
	display, modal := "none", "false"
	if shown {
		display, modal = "grid", "true"
	}
	overlay.Get("style").Set("display", display)
	dialog.Call("setAttribute", "aria-modal", modal)
}
