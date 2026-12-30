// SPDX-License-Identifier: MIT

package design

import (
	"math"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
)

const (
	// tooSoon is how quickly a second press follows the first when a person means one: a double click.
	tooSoon = 500 * time.Millisecond
	// sameSpot is how far apart two such presses lie, in pixels.
	sameSpot = 16
)

// presses remembers the last press of a finger or a mouse. The first press can put something else under the finger:
// whoever tapped an account twice stood on the page of its transactions, because the button to it had come there. Such a
// second press does nothing. Pressing the same control again and again works as ever.
type presses struct {
	mu   sync.Mutex
	at   time.Duration // since the page was opened
	x, y float64
	on   pressed
}

// pressed is what lies under a press, or has the focus when a key presses it.
type pressed interface {
	same(other pressed) bool
	// gone reports that it left the page since, or cannot be pressed any more.
	gone() bool
	// writes reports that people type into it, where a space is only a space.
	writes() bool
}

// second reports that a press belongs to the one before it and would hit something else. keep remembers it otherwise.
func (p *presses) second(at time.Duration, x, y float64, on pressed, keep bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.on != nil && at-p.at < tooSoon && math.Abs(x-p.x) <= sameSpot && math.Abs(y-p.y) <= sameSpot && !p.on.same(on) {
		return true
	}
	if keep {
		p.at, p.x, p.y, p.on = at, x, y, on
	}
	return false
}

// mightBeSecond reports whether a press at (x, y) is close enough to the last remembered press to
// be a double press, letting mousedown skip DOM inspection when no recent press was near this spot.
func (p *presses) mightBeSecond(x, y float64) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.on != nil && math.Abs(x-p.x) <= sameSpot && math.Abs(y-p.y) <= sameSpot
}

// listen keeps second presses from everything on the page. near is any element of it. A list of choices opens when the
// button of the mouse goes down, so that is looked at too.
func (p *presses) listen(near *h.ElRef) h.Item {
	on := func(event string, keep bool) h.Item {
		return h.OnDocument(event, func(e h.Event) {
			if e.Detail() == 0 { // a key, or a press that another one stands for
				return
			}
			x, y := e.ClientX(), e.ClientY()
			if !keep && !p.mightBeSecond(x, y) {
				return
			}
			under, at := underPress(near, x, y)
			if under != nil && p.second(at, x, y, under, keep) {
				e.PreventDefault()
				e.StopPropagation()
			}
		}, h.Capture())
	}
	return h.Group(on("mousedown", false), on("click", true))
}

// keyPresses remembers the last control that Enter or the space bar pressed. When that control goes away, something
// else gets the focus: whoever pressed Enter twice on "Tick all" had unticked the first line, and twice on "Archive"
// opened the next account. Such a second press does nothing. Any other key in between shows that a person chose anew.
type keyPresses struct {
	mu sync.Mutex
	at time.Duration // since the page was opened
	on pressed
}

// second reports that a key belongs to the press before it and would hit something else. It remembers it otherwise.
func (p *keyPresses) second(key string, at time.Duration, on pressed) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if key != "Enter" && key != " " || on != nil && key == " " && on.writes() {
		p.on = nil
		return false
	}
	if on == nil {
		return false
	}
	if p.on != nil && at-p.at < tooSoon && p.on.gone() && !p.on.same(on) {
		return true
	}
	p.at, p.on = at, on
	return false
}

// stops keeps such a second press from everything on the page. near is any element of it.
func (p *keyPresses) stops(e h.Event, near *h.ElRef) bool {
	if e.Repeat() {
		return false
	}
	on, at := underKeys(near)
	if !p.second(e.Key(), at, on) {
		return false
	}
	e.PreventDefault()
	e.StopPropagation()
	return true
}
