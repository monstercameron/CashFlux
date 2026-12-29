// SPDX-License-Identifier: MIT

//go:build js && wasm

package design

import (
	"strings"
	"time"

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

// element is a control in the browser, or whatever else was pressed.
type element struct {
	id, name string
	node     any
	is       func(node any) bool
}

// same also holds for a control that was drawn anew, which has the same id and name.
func (e element) same(other pressed) bool {
	o, ok := other.(element)
	return ok && (e.is(o.node) || e.id != "" && e.id == o.id && e.name == o.name)
}

// underPress is the control at a place of the window, or the element there when it is none, and when the person
// pressed. A page that is busy hears of a press late.
func underPress(near *h.ElRef, x, y float64) (pressed, time.Duration) {
	at, ok := near.JS()
	if !ok {
		return nil, 0
	}
	page := at.Get("ownerDocument")
	node, event := page.Call("elementFromPoint", x, y), page.Get("defaultView").Get("event")
	if !node.Truthy() || !event.Truthy() {
		return nil, 0
	}
	if control := node.Call("closest", "button, a, label, input, select, textarea, summary, [role]"); control.Truthy() {
		node = control
	}
	name := node.Call("getAttribute", "aria-label")
	if !name.Truthy() {
		name = node.Get("textContent")
	}
	return element{id: node.Get("id").String(), name: name.String(), node: node, is: func(other any) bool { return node.Call("isSameNode", other).Bool() }},
		time.Duration(event.Get("timeStamp").Float() * float64(time.Millisecond))
}
