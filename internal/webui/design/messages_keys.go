// SPDX-License-Identifier: MIT

package design

import (
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// openSurface is a drawer, a question, the picture viewer or a command list that is open.
const openSurface = `[aria-modal="true"]:is([role="dialog"], [role="alertdialog"])`

func isAltZ(e h.Event) bool {
	return isAltZData(e.Key(), e.Code(), e.AltKey(), e.CtrlKey(), e.MetaKey(), e.ShiftKey())
}

func isAltZData(key, code string, alt, ctrl, meta, shift bool) bool {
	return (strings.EqualFold(key, "z") || code == "KeyZ") && alt && !ctrl && !meta && !shift
}

func isToastNavKey(e h.Event) bool {
	return isToastNavKeyData(e.Key(), e.Code(), e.AltKey(), e.CtrlKey(), e.MetaKey(), e.ShiftKey())
}

func isToastNavKeyData(key, code string, alt, ctrl, meta, shift bool) bool {
	if isAltZData(key, code, alt, ctrl, meta, shift) {
		return true
	}
	switch key {
	case "Tab", "F6", "Enter", " ", "ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight":
		return true
	}
	return false
}

// tab takes the buttons of the messages in as the last stops of what is open. The focus trap of a dialog
// knows only what is inside it, and nothing can be added to it: monstercameron/GoWebFrameWerks#245.
// It hears the key before the trap does.
func (m *Toaster) tab(e h.Event) {
	altZ := isAltZ(e)
	f6 := e.Key() == "F6" && !e.CtrlKey() && !e.MetaKey() && !e.AltKey() && !e.ShiftKey()
	nav := isToastNavKey(e)
	m.mu.Lock()
	m.pointerDown = false
	if nav {
		m.keyNav = true
	}
	m.mu.Unlock()
	if m.escapeFocusedToast(e) {
		return
	}
	if altZ || f6 {
		open := topSurface(m.region)
		if open != nil {
			return
		}
		said := stops(m.region)
		if len(said) == 0 {
			return
		}
		m.noteFocus(e)
		m.mu.Lock()
		m.focusedByKey = true
		m.mu.Unlock()
		e.PreventDefault()
		e.StopPropagation()
		pickToastStop(said).Focus()
		return
	}
	if e.Key() != "Tab" || e.CtrlKey() || e.MetaKey() || e.AltKey() {
		return
	}
	open := topSurface(m.region)
	if open == nil {
		return
	}
	said := stops(m.region)
	if len(said) == 0 {
		return
	}
	theirs, step := stops(open), 1
	if e.ShiftKey() {
		step = -1
	}
	all := slices.Concat(theirs, said)
	at := slices.IndexFunc(all, hasFocus)
	if hasFocus(open) { // the surface itself, as after it opened without a field
		switch {
		case step < 0:
			at = 0
		case len(theirs) == 0:
			at = len(all) - 1
		default:
			at = -1
		}
	}
	to := (at + step + len(all)) % len(all)
	if at < 0 || at < len(theirs) && to < len(theirs) {
		return // the browser goes there by itself
	}
	switch {
	case to < len(theirs):
		m.setLeft(nil)
	case at < len(theirs):
		m.setLeft(all[at])
	}
	e.PreventDefault()
	e.StopPropagation()
	all[to].Focus()
}

// escapeFocusedToast closes the focused toast on Escape and returns focus to where it came from
// without letting Escape leak to an underlying drawer or page.
func (m *Toaster) escapeFocusedToast(e h.Event) bool {
	if e.Key() != "Escape" || e.CtrlKey() || e.MetaKey() || e.AltKey() || e.ShiftKey() {
		return false
	}
	if m.region == nil || !holdsFocus(m.region) {
		return false
	}
	id := m.focusedToastID()
	if id == "" {
		return false
	}
	e.PreventDefault()
	e.StopPropagation()
	m.Dismiss(id)
	rx.AfterCommit(m.app, m.leaveToast)
	return true
}

func (m *Toaster) focusedToastID() string {
	m.mu.Lock()
	ids := slices.Clone(m.order)
	m.mu.Unlock()
	for _, id := range slices.Backward(ids) {
		if card := m.region.Find("#" + id); card != nil && card.IsConnected() && holdsFocus(card) {
			return id
		}
	}
	if len(ids) > 0 {
		return ids[len(ids)-1]
	}
	return ""
}

// topSurface is what is open on top, or nil. What lies below it is inert.
func topSurface(from *h.ElRef) *h.ElRef {
	open := from.Closest("body").FindAll(`[aria-modal="true"][role="dialog"], [aria-modal="true"][role="alertdialog"]`) // openSurface, in words that tests know too
	for _, el := range slices.Backward(open) {
		if !el.Closest("[inert]").IsConnected() {
			return el
		}
	}
	return nil
}

// stops are what Tab reaches inside an element, in order. Of radio buttons that is the chosen one.
func stops(in *h.ElRef) []*h.ElRef {
	const reached = `:is(a[href], button, input:not([type="hidden"], [type="radio"]), input[type="radio"]:checked, select, textarea, summary, [tabindex]):not(:disabled, [tabindex="-1"], [inert] *, ` + foldedSelector + `, ` + foldedSelector + ` *)`
	return slices.DeleteFunc(in.FindAll(reached), func(el *h.ElRef) bool {
		r := el.BoundingRect()
		return r.Width <= 0 || r.Height <= 0
	})
}
