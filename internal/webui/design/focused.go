// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"sync/atomic"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
)

// focusProbe answers the questions about the focus.
type focusProbe struct {
	holds, has, lost func(*h.ElRef) bool
	// identity and inFold are optional.
	identity func(*h.ElRef) (id, name string)
	inFold   func(*h.ElRef) bool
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

func identity(el *h.ElRef) (id, name string) {
	if p := focusProbed.Load(); p != nil && p.identity != nil {
		return p.identity(el)
	}
	return "", ""
}

func inFold(el *h.ElRef) bool {
	p := focusProbed.Load()
	return p != nil && p.inFold != nil && p.inFold(el)
}

func writesLines(*h.ElRef) bool { return false }

func underPress(*h.ElRef, float64, float64) (pressed, time.Duration) { return nil, 0 }

func underKeys(*h.ElRef) (pressed, time.Duration) { return nil, 0 }

func chosenIn(group *h.ElRef) *h.ElRef { return group.Find(`input[type="radio"][checked]`) }
