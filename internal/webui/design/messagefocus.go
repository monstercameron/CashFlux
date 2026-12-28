// SPDX-License-Identifier: MIT

package design

import "github.com/monstercameron/GoWebFrameWerks/h"

// setLeft keeps el as the place to go back to, and how to find it again should its row be drawn anew.
func (m *Toaster) setLeft(el *h.ElRef) {
	m.left, m.leftPlace = el, place{}
	if el == nil {
		return
	}
	ctrl := el.Data(controlKey)
	if ctrl == "" {
		ctrl = el.Closest("[data-" + controlKey + "]").Data(controlKey)
	}
	m.leftPlace = place{el.Closest("[data-group]").Data("group"), rowOf(el), ctrl}
}

// noteFocus remembers the last focused control outside the toast region so Undo can return focus there.
func (m *Toaster) noteFocus(h.Event) {
	if m.region == nil {
		return
	}
	if body := m.region.Closest("body"); body.IsConnected() {
		if el := body.Find(":focus"); el.IsConnected() && !el.Closest("[data-toast-width]").IsConnected() && !focusLost(body) {
			m.setLeft(el)
			showWhole(el)
			m.spot = spotOf(el)
		}
	}
}

// leaveToast moves focus out of a toast whose action just dismissed it, even while its exit transition
// keeps the button momentarily mounted.
func (m *Toaster) leaveToast() { m.returnFocus(true) }

// restoreFocus returns focus after a toast closes, preventing focus from dropping to body.
func (m *Toaster) restoreFocus() { m.returnFocus(false) }

// returnFocus puts the focus back where it was. It leaves a focus that is somewhere on the page alone;
// one inside a message moves only with allowInToast.
func (m *Toaster) returnFocus(allowInToast bool) {
	if m.region == nil {
		return
	}
	body := m.region.Closest("body")
	if !body.IsConnected() || (!focusLost(body) && (!allowInToast || !holdsFocus(m.region))) {
		return
	}
	if !allowInToast && m.leftPlace == (place{}) && m.passes() {
		return
	}
	if target := m.focusTarget(body); target != nil {
		m.setLeft(nil)
		target.Focus()
	}
}

// passes reports that passOn finds the new self of the control that had the focus, or the nearest one: better than the
// top of the page, when an answer draws its own button anew and a message comes at the same time.
func (m *Toaster) passes() bool {
	return m.left != nil && m.spot.el == m.left && !m.left.IsConnected() && m.spot.within.IsConnected()
}

// focusTarget is where the focus was, its new self when the row was drawn anew, or else the top of what is open.
func (m *Toaster) focusTarget(body *h.ElRef) *h.ElRef {
	if m.left != nil && m.left.IsConnected() {
		return m.left
	}
	if el := findRecreatedControl(body, m.leftPlace); el != nil {
		return el
	}
	if top := topSurface(m.region); top != nil {
		return top
	}
	for _, sel := range []string{"[data-page] h1", "main"} {
		if el := body.Find(sel); el.IsConnected() {
			return el
		}
	}
	return nil
}

// findRecreatedControl recovers a list row control after a row-rebuilding shortcut such as r.
func findRecreatedControl(body *h.ElRef, at place) *h.ElRef {
	if at.row == "" && at.group == "" {
		return nil
	}
	rows := rowsIn(body)
	if at.row != "" {
		if el := pickRowControl(rows, at.row, at.control); el != nil {
			return el
		}
	}
	if at.group != "" {
		for _, grp := range body.FindAll("[data-group]") {
			if grp.Data("group") != at.group {
				continue
			}
			if el := pickRowControl(rowsIn(grp), "", at.control); el != nil {
				return el
			}
			if head := grp.Find(`[data-control="heading"]`); head.IsConnected() {
				return head
			}
		}
	}
	return pickRowControl(rows, "", at.control)
}

// pickRowControl returns the wanted control of a row, or else its title, or else its first control. Without
// a rowID it takes the first row that has any.
func pickRowControl(rows []*h.ElRef, rowID, want string) *h.ElRef {
	for _, row := range rows {
		if rowID != "" && row.Data("row") != rowID {
			continue
		}
		var title, first *h.ElRef
		for _, el := range row.FindAll("[data-" + controlKey + "]") {
			if el.Closest("[disabled]").IsConnected() {
				continue
			}
			ctrl := el.Data(controlKey)
			if want != "" && ctrl == want {
				return focusable(el)
			}
			if title == nil && ctrl == "title" {
				title = focusable(el)
			}
			if first == nil {
				first = focusable(el)
			}
		}
		if title != nil {
			return title
		}
		if first != nil {
			return first
		}
		if all := stops(row); len(all) > 0 {
			return all[0]
		}
	}
	return nil
}
