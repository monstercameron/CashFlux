// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"sync/atomic"

	"github.com/monstercameron/GoWebFrameWerks/h"
)

// focusProbe answers the questions about the focus.
type focusProbe struct {
	holds, has, lost func(*h.ElRef) bool
}

// focusProbed is what answers outside of a browser, nil for "no" to everything. Nothing can be asked for
// the focus there: the testkit of Werks ends a test that uses a selector such as ":focus" or ":checked".
// Internal tests may set it to testkit's FocusedID. A timer of an earlier test may still ask meanwhile.
var focusProbed atomic.Pointer[focusProbe]

func holdsFocus(el *h.ElRef) bool {
	p := focusProbed.Load()
	return p != nil && p.holds(el)
}

func hasFocus(el *h.ElRef) bool {
	p := focusProbed.Load()
	return p != nil && p.has(el)
}

func focusLost(root *h.ElRef) bool {
	p := focusProbed.Load()
	return p != nil && p.lost(root)
}

func chosenIn(group *h.ElRef) *h.ElRef { return group.Find(`input[type="radio"][checked]`) }
