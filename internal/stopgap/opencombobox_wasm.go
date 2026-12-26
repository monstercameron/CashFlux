// SPDX-License-Identifier: MIT

//go:build js && wasm

package stopgap

import "github.com/monstercameron/GoWebFrameWerks/h"

// OpenCombobox opens a closed kit.Combobox by activating its sibling chevron button when the input
// itself is clicked.
//
// Temporary until GoWebFrameWidgets exposes click-to-open on kit.ComboboxOpts:
// https://github.com/monstercameron/CashFlux/issues/295
func OpenCombobox(el *h.ElRef) {
	if el == nil {
		return
	}
	val, ok := el.JS()
	if !ok || val.IsUndefined() || val.IsNull() {
		return
	}
	if expanded := val.Call("getAttribute", "aria-expanded"); !expanded.IsNull() && !expanded.IsUndefined() && expanded.String() == "true" {
		return
	}
	wrap := val.Call("closest", "div")
	if wrap.IsUndefined() || wrap.IsNull() {
		return
	}
	btn := wrap.Call("querySelector", "button[aria-controls]")
	if btn.IsUndefined() || btn.IsNull() {
		return
	}
	btn.Call("click")
}
