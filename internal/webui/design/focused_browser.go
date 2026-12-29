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
	id, name     string
	node         any
	is           func(node any) bool
	left, typing func() bool
}

// same also holds for a control that was drawn anew, which has the same id and name.
func (e element) same(other pressed) bool {
	o, ok := other.(element)
	return ok && (e.is(o.node) || e.id != "" && e.id == o.id && e.name == o.name)
}

func (e element) gone() bool { return e.left() }

func (e element) writes() bool { return e.typing() }

// typesSelector is what people type into.
const typesSelector = `textarea, input:not([type="checkbox"], [type="radio"], [type="button"], [type="submit"])`

// node is what the browser hands out for an element or an event.
type node[N any] interface {
	Get(name string) N
	Call(name string, args ...any) N
	Truthy() bool
	Bool() bool
	Int() int
	Float() float64
	String() string
}

// underPress is the control at a place of the window, or the element there when it is none, and when the person
// pressed. A page that is busy hears of a press late. Using event.target avoids elementFromPoint's forced layout.
func underPress(near *h.ElRef, x, y float64) (pressed, time.Duration) {
	at, ok := near.JS()
	if !ok {
		return nil, 0
	}
	page := at.Get("ownerDocument")
	if event := page.Get("defaultView").Get("event"); event.Truthy() {
		target := event.Get("target")
		if target.Truthy() && target.Get("nodeType").Int() == 3 {
			target = target.Get("parentElement")
		}
		if target.Truthy() && target.Get("closest").Truthy() {
			return pressedElement(target, page)
		}
	}
	return pressedElement(page.Call("elementFromPoint", x, y), page)
}

// underKeys is the control that has the focus, which a key presses, and when the person pressed it.
func underKeys(near *h.ElRef) (pressed, time.Duration) {
	at, ok := near.JS()
	if !ok {
		return nil, 0
	}
	page := at.Get("ownerDocument")
	focused := page.Get("activeElement")
	if !focused.Truthy() || focused.Get("tagName").String() == "BODY" {
		return nil, 0
	}
	return pressedElement(focused, page)
}

func pressedElement[N node[N]](found, page N) (pressed, time.Duration) {
	event := page.Get("defaultView").Get("event")
	if !found.Truthy() || !event.Truthy() {
		return nil, 0
	}
	if control := found.Call("closest", "button, a, label, input, select, textarea, summary, [role]"); control.Truthy() {
		found = control
	}
	name := found.Call("getAttribute", "aria-label")
	if !name.Truthy() {
		name = found.Get("textContent")
	}
	return element{
		id: found.Get("id").String(), name: name.String(), node: found,
		is: func(other any) bool { return found.Call("isSameNode", other).Bool() },
		left: func() bool {
			return !found.Get("isConnected").Bool() || found.Call("matches", ":disabled").Bool() || found.Call("getClientRects").Get("length").Int() == 0
		},
		typing: func() bool { return found.Call("matches", typesSelector).Bool() },
	}, time.Duration(event.Get("timeStamp").Float() * float64(time.Millisecond))
}
