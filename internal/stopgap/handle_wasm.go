// SPDX-License-Identifier: MIT

//go:build js && wasm

package stopgap

import "github.com/monstercameron/GoWebFrameWerks/h"

// observable is the value the framework's observers accept for an element.
func observable(el *h.ElRef) any {
	v, ok := el.JS()
	if !ok {
		return nil
	}
	return v
}
