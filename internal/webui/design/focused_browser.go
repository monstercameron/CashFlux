// SPDX-License-Identifier: MIT

//go:build js && wasm

package design

import (
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
)

// holdsFocus reports whether something in el has the focus, and hasFocus whether el itself has it.
func holdsFocus(el *h.ElRef) bool { return el.Find(":focus").IsConnected() }

func hasFocus(el *h.ElRef) bool { return el.Closest(":focus").IsConnected() }

// focusLost reports whether focus is missing or landed on body or main instead of a control.
func focusLost(root *h.ElRef) bool {
	return !holdsFocus(root) || hasFocus(root) || root.Find("main:focus").IsConnected()
}

// identity returns the id and the name of a control, also after it left the page.
func identity(el *h.ElRef) (id, name string) {
	at, ok := el.JS()
	if !ok {
		return "", ""
	}
	if name = at.Call("getAttribute", "aria-label").String(); !at.Call("hasAttribute", "aria-label").Bool() {
		name = strings.TrimSpace(at.Get("textContent").String())
	}
	return at.Get("id").String(), name
}

// writesLines reports that somebody types into a text of several lines, anywhere on the page.
func writesLines(near *h.ElRef) bool {
	return near.Closest("body").Find("textarea:focus").IsConnected()
}

// inFold reports whether the control is in the closed part of a disclosure, where nothing can have the focus.
func inFold(el *h.ElRef) bool { return el.Closest(foldedSelector).IsConnected() }

// chosenIn is the chosen radio button of a group.
func chosenIn(group *h.ElRef) *h.ElRef { return group.Find(`input[type="radio"]:checked`) }
