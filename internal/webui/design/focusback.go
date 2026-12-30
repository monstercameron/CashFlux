// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"math"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"
)

// spot is the control that had the focus last, and where it stood. A browser drops the focus when that control
// leaves the page, and whoever uses the keyboard or a screen reader is back at the top: a bill that was marked
// as paid takes its button along, and an open drawer that follows the books is drawn anew.
type spot struct {
	el *h.ElRef
	// within is the open drawer, or else the page, in which its place is taken by another control.
	within *h.ElRef
	// title is the heading of the page, which stays for as long as that page does. A drawer has none.
	title *h.ElRef
	at    h.Rect
}

const (
	// settling is how long the page has to stay as it is before the focus is passed on. Whatever took the control
	// away may move the focus itself, and what takes its place may come a moment later.
	settling = 100 * time.Millisecond
	// typedIntoSelector are the controls that open the keyboard of a phone.
	typedIntoSelector = "input, select, textarea"
	// foldedSelector is the part of a disclosure that shows only while it is open.
	foldedSelector = "details:not([open]) > :not(summary)"
	// deletesSelector is the sign on every control that deletes something.
	deletesSelector = `[data-glyph="trash"]`
)

func spotOf(el *h.ElRef) spot {
	within := el.Closest(`[role="dialog"], [role="alertdialog"], main`)
	out := spot{el: el, within: within, at: el.BoundingRect()}
	if title := within.Find("h1"); title.IsConnected() {
		out.title = title
	}
	return out
}

// pressed notes where the control stands now: the page may have scrolled since the focus came.
func (m *Toaster) pressed(h.Event) {
	if m.spot.el.IsConnected() {
		m.spot.at = m.spot.el.BoundingRect()
	}
}

// heir is the control that takes the place: the same one drawn anew, or else one of the same name, or else the
// nearest that may take it. On another page the focus is at the top, as after every link: the nearest button there could
// do something that nobody has read about yet.
func (s spot) heir() *h.ElRef {
	id, name := identity(s.el)
	if again := s.again(id); again != nil {
		return again
	}
	if s.title != nil && !s.title.IsConnected() {
		return s.within
	}
	var best *h.ElRef
	var bestNamed bool
	var bestFar float64
	for _, el := range stops(s.within) {
		if !s.mayGoTo(el) {
			continue
		}
		_, called := identity(el)
		named, far := name != "" && called == name, distance(s.at, el.BoundingRect())
		if best == nil || named && !bestNamed || named == bestNamed && far < bestFar {
			best, bestNamed, bestFar = el, named, far
		}
	}
	return best
}

// mayGoTo reports whether the focus may go to a control that is only the nearest. It goes into a field only when it came
// from one, and to a control that deletes only when that was one: whoever presses Enter twice on "Move $500" does not
// mean to delete the rule below it.
func (s spot) mayGoTo(to *h.ElRef) bool {
	if to.Closest(typedIntoSelector).IsConnected() && s.el.Closest(typedIntoSelector) == nil {
		return false
	}
	return !to.Find(deletesSelector).IsConnected() || s.el.Find(deletesSelector) != nil
}

// again is the same control drawn anew, if it can have the focus.
func (s spot) again(id string) *h.ElRef {
	if id == "" {
		return nil
	}
	el := s.within.Find(`[id="` + id + `"]`)
	if !el.IsConnected() || el.Closest("[disabled]").IsConnected() || inFold(el) {
		return nil
	}
	return el
}

func distance(a, b h.Rect) float64 {
	return math.Hypot(a.Left+a.Width/2-b.Left-b.Width/2, a.Top+a.Height/2-b.Top-b.Height/2)
}

// watchFocus gives the focus back when the control that had it leaves the page and nothing else takes it.
func (m *Toaster) watchFocus(ctx context.Context, el *h.ElRef) {
	body := el.Closest("body")
	settled := rx.Debounce(ctx, settling, func() { m.passOn(body) })
	observers.ObserveMutation(ctx, body, observers.MutationOpts{ChildList: true, Subtree: true}, func() {
		if m.spot.el != nil && !m.spot.el.IsConnected() {
			settled()
		}
	})
}

// passOn moves a focus that is nowhere to the heir. While the page still loads it waits for the next change.
func (m *Toaster) passOn(body *h.ElRef) {
	from := m.spot
	if from.el == nil || from.el.IsConnected() || holdsFocus(body) || !from.within.IsConnected() {
		return
	}
	if from.within.Find(`[aria-busy="true"]`).IsConnected() {
		return
	}
	m.spot = spot{}
	if heir := from.heir(); heir != nil {
		heir.Focus()
	}
}
